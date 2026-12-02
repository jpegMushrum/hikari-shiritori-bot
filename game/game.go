package game

import (
	"bakalover/hikari-bot/dict"
	"bakalover/hikari-bot/util"
	"fmt"
	"log"
	"math/rand"

	tele "gopkg.in/telebot.v3"
)

var possibleHiraganaStart = []string{
	"あ", "い", "う", "え", "お",
	"か", "き", "く", "け", "こ",
	"さ", "し", "す", "せ", "そ",
	"た", "ち", "つ", "て", "と",
	"な", "に", "ぬ", "ね", "の",
	"は", "ひ", "ふ", "へ", "ほ",
	"ま", "み", "む", "め", "も",
	"や", "ゆ", "よ",
	"ら", "り", "る", "れ", "ろ",
	"わ",
	"が", "ぎ", "ぐ", "げ", "ご",
	"ざ", "じ", "ず", "ぜ", "ぞ",
	"だ", "で", "ど",
	"ば", "び", "ぶ", "べ", "ぼ",
	"ぱ", "ぴ", "ぷ", "ぺ", "ぽ",
}

func (gs *GameState) randomizeStart() (string, error) {
	db := gs.dbConn

	initKana := possibleHiraganaStart[rand.Intn(len(possibleHiraganaStart))]

	db.AddWord(util.GetGameKey(gs.ctk), initKana, initKana, "DUMMY_USER", 0)
	if db.Error != nil {
		return "", fmt.Errorf("randomize start error: %w", db.Error)
	}

	return initKana, nil
}

func (gs *GameState) addPlayer(ctx tele.Context) error {
	db := gs.dbConn

	db.AddPlayer(util.GetGameKey(gs.ctk), util.ID(ctx), util.Username(ctx), util.FirstName(ctx))
	if db.Error != nil {
		return db.Error
	}

	return nil
}

func (gs *GameState) playerExists(ctx tele.Context) (bool, error) {
	db := gs.dbConn

	result := db.CheckPlayerExistence(util.GetGameKey(gs.ctk), util.Username(ctx))
	if db.Error != nil {
		return false, db.Error
	}

	return result, nil
}

func (gs *GameState) lastWord() (string, string, error) {
	db := gs.dbConn

	word, read := db.LastWord(util.GetGameKey(gs.ctk))
	if db.Error != nil {
		return "", "", fmt.Errorf("last word game error: %w", db.Error)
	}

	return word, read, nil
}

func (gs *GameState) addWord(ctx tele.Context, word string, kana string) error {
	db := gs.dbConn

	db.AddWord(util.GetGameKey(gs.ctk), word, kana, util.Username(ctx), util.ID(ctx))
	if db.Error != nil {
		return fmt.Errorf("add word game error: %w", db.Error)
	}

	return nil
}

func (gs *GameState) StartGame() (string, error) {
	db := gs.dbConn
	db.Reset()

	db.ClearGame(util.GetGameKey(gs.ctk))

	if db.Error != nil {
		return "", fmt.Errorf("start game error: %w", db.Error)
	}

	return gs.randomizeStart()
}

func (gs *GameState) StopGame() error {
	db := gs.dbConn
	db.Reset()

	db.ClearGame(util.GetGameKey(gs.ctk))
	if db.Error != nil {
		return fmt.Errorf("stop game error: %w", db.Error)
	}

	return nil
}

func (gs *GameState) HandleNextWord(ctx tele.Context) (WordHandleResult, error) {
	db := gs.dbConn
	db.Reset()

	nextWord := ctx.Text()
	if !isJapSuitable(nextWord) {
		return WordNotJapanese, nil
	}

	ok, err := gs.playerExists(ctx)
	if err != nil {
		return GotError, fmt.Errorf("handle next word game error: %w", err)
	}
	if !ok {
		err := gs.addPlayer(ctx)
		if err != nil {
			return GotError, fmt.Errorf("handle next word game error: %w", err)
		}
	}

	nextPerson := ctx.Sender()

	ok, err = gs.isTheLastPerson(nextPerson)
	if err != nil {
		return GotError, fmt.Errorf("handle next word game error: %w", err)
	}
	if ok {
		return FoundLastPerson, nil
	}

	lastWord, lastKana, err := gs.lastWord()
	if err != nil {
		return GotError, fmt.Errorf("handle next word game error: %w", err)
	}

	log.Printf("Last Word: %s, %s", lastWord, lastKana)

	var selected dict.Match
	var answered bool
	var definitions string
	for _, dictionary := range gs.dicts {
		match, err := dictionary.Search(nextWord)
		if err != nil {
			log.Printf("Dictionary %s: %v", dictionary.Repr(), err)
			continue
		}
		if !answered {
			selected = match
			answered = true
		}
		if match.Word == selected.Word && match.Reading == selected.Reading && match.Definition != "" {
			definitions += fmt.Sprintf("- %s: %s\n", dictionary.Repr(), match.Definition)
		}
	}
	if !answered {
		return DictsNotAnswering, nil
	}
	if selected.Word == "" {
		return NoSuchWord, nil
	}
	if !selected.IsNoun {
		return NoSpeachPart, nil
	}

	ok = gs.isDoubled(selected.Word)
	if db.Error != nil {
		return GotError, fmt.Errorf("handle next word game error: %w", db.Error)
	}
	if ok {
		return GotDoubledWord, nil
	}

	if getLastKana(lastKana) != getFirstKana(selected.Reading) {
		return CantJoinWords, nil
	}
	if isEnd(selected.Reading) {
		wordInfo := wordInfo(ctx, "Слово не подходит", selected, definitions)
		gs.ResultMessage = "Раунд завершён, введено завершающее слово!\n\n" + wordInfo

		return GotEndWord, nil
	}

	wordInfo := wordInfo(ctx, "Слово подходит", selected, definitions)
	wordInfo += fmt.Sprintf("\nСледующее слово начинается с: 「%c」", getLastKana(selected.Reading))
	gs.ResultMessage = wordInfo

	err = gs.addWord(ctx, selected.Word, selected.Reading)
	if err != nil {
		return GotError, fmt.Errorf("handle next word game error: %w", err)
	}

	return Success, nil
}

func wordInfo(ctx tele.Context, msg string, match dict.Match, definitions string) string {
	wordInfo := fmt.Sprintf("%v, %v!\n%s「%s」\n-----------------------\n",
		msg,
		ctx.Message().Sender.FirstName,
		match.Word,
		match.Reading,
	)

	return wordInfo + definitions
}

func (gs *GameState) FormStats(loser *tele.User) (string, error) {
	db := gs.dbConn
	players := db.AllPlayers(util.GetGameKey(gs.ctk))

	if db.Error != nil {
		return "", fmt.Errorf("form stats game error: %w", db.Error)
	}

	stats := "Результаты раунда:\n"
	for i, p := range players {

		if loser != nil && p.ID == loser.ID {
			stats += fmt.Sprintf("%v) %s, Счёт: %v (Проигравший)\n", i+1, p.FirstName, p.Score)
		} else {
			stats += fmt.Sprintf("%v) %s, Счёт: %v\n", i+1, p.FirstName, p.Score)
		}
	}

	return stats, nil
}

func (gs *GameState) Continue() (bool, string, error) {
	db := gs.dbConn

	lastWord, lastKana := db.LastWord(util.GetGameKey(gs.ctk))
	if db.Error != nil {
		return false, "", fmt.Errorf("continue game error: %w", db.Error)
	}

	if lastWord == "" && lastKana == "" {
		return false, "", nil
	} else {
		return true, string(getLastKana(lastKana)), nil
	}
}
