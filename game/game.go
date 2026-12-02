package game

import (
	"bakalover/hikari-bot/dao"
	"bakalover/hikari-bot/dict"
	"bakalover/hikari-bot/util"
	"errors"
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

func (gs *GameState) StartGame() (string, error) {
	kana := possibleHiraganaStart[rand.Intn(len(possibleHiraganaStart))]
	err := gs.dbConn.StartGame(util.GetGameKey(gs.ctk), kana)
	return kana, err
}

func (gs *GameState) HandleNextWord(ctx tele.Context) (WordHandleResult, error) {
	if !isJapSuitable(ctx.Text()) {
		return WordNotJapanese, nil
	}
	sender := ctx.Sender()
	player := dao.Player{UserID: sender.ID, Username: sender.Username, FirstName: sender.FirstName}
	key := util.GetGameKey(gs.ctk)
	result, err := gs.play(ctx, key, player)
	if err != nil {
		return GotError, err
	}
	// An unsuccessful Japanese attempt still puts the participant on the
	// scoreboard, including a player who loses on their very first turn.
	if result != Success {
		if err := gs.dbConn.RegisterPlayer(key, player); err != nil {
			return GotError, fmt.Errorf("register player: %w", err)
		}
	}
	return result, nil
}

func (gs *GameState) play(ctx tele.Context, key dao.GameKey, player dao.Player) (WordHandleResult, error) {
	last, err := gs.dbConn.LastWord(key)
	if err != nil {
		return GotError, fmt.Errorf("read last move: %w", err)
	}
	if last.UserID == player.UserID {
		return FoundLastPerson, nil
	}
	nextWord := ctx.Text()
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

	repeated, err := gs.dbConn.WordExists(key, selected.Word)
	if err != nil {
		return GotError, fmt.Errorf("check word: %w", err)
	}
	if repeated {
		return GotDoubledWord, nil
	}

	if getLastKana(last.Kana) != getFirstKana(selected.Reading) {
		return CantJoinWords, nil
	}
	if isEnd(selected.Reading) {
		wordInfo := wordInfo(ctx, "Слово не подходит", selected, definitions)
		gs.ResultMessage = "Раунд завершён, введено завершающее слово!\n\n" + wordInfo

		return GotEndWord, nil
	}

	err = gs.dbConn.RecordMove(key, player, selected.Word, selected.Reading)
	if errors.Is(err, dao.ErrRepeatedWord) {
		return GotDoubledWord, nil
	}
	if err != nil {
		return GotError, fmt.Errorf("record move: %w", err)
	}
	wordInfo := wordInfo(ctx, "Слово подходит", selected, definitions)
	wordInfo += fmt.Sprintf("\nСледующее слово начинается с: 「%c」", getLastKana(selected.Reading))
	gs.ResultMessage = wordInfo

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

func (gs *GameState) FinishGame(loser *tele.User) (string, error) {
	db := gs.dbConn
	players, err := db.FinishGame(util.GetGameKey(gs.ctk))

	if err != nil {
		return "", fmt.Errorf("finish game: %w", err)
	}

	stats := "Результаты раунда:\n"
	for i, p := range players {

		if loser != nil && p.UserID == loser.ID {
			stats += fmt.Sprintf("%v) %s, Счёт: %v (Проигравший)\n", i+1, p.FirstName, p.Score)
		} else {
			stats += fmt.Sprintf("%v) %s, Счёт: %v\n", i+1, p.FirstName, p.Score)
		}
	}

	return stats, nil
}

func (gs *GameState) Continue() (bool, string, error) {
	last, err := gs.dbConn.LastWord(util.GetGameKey(gs.ctk))
	if err != nil || last.Word == "" {
		return false, "", err
	}
	return true, string(getLastKana(last.Kana)), nil
}
