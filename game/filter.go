package game

import (
	"bakalover/hikari-bot/util"
	"errors"
	"log"
	"strings"
	"unicode"

	_ "github.com/lib/pq"
	"gopkg.in/telebot.v3"
)

const (
	deadEnd1 = "ん"
	deadEnd2 = "ン"
)

var smallKana = []rune{
	'ォ', 'ぉ', 'ァ', 'ぁ', 'ゥ', 'ぅ', 'ェ', 'ぇ',
	'ィ', 'ぃ', 'ャ', 'ゃ', 'ョ', 'ょ', 'ュ', 'ゅ',
}

var smallKanaMappings = map[rune]rune{
	'ォ': 'オ', 'ァ': 'ア', 'ゥ': 'ウ', 'ェ': 'エ', 'ィ': 'イ', 'ャ': 'ヤ', 'ョ': 'ヨ', 'ュ': 'ユ',
	'ぉ': 'お', 'ぁ': 'あ', 'ぅ': 'う', 'ぇ': 'え', 'ぃ': 'い', 'ゃ': 'や', 'ょ': 'よ', 'ゅ': 'ゆ',
}

func isSmall(kana rune) bool {
	for _, char := range smallKana {
		if char == kana {
			return true
		}
	}
	return false
}

func toBigKana(small rune) rune {
	if converted, ok := smallKanaMappings[small]; ok {
		return converted
	} else {
		log.Println("Cannot find small kana to transform")
		return 0
	}
}

func getLastKana(s string) rune {
	var last rune

	for _, r := range s {
		if r == 'ー' {
			continue
		}

		if unicode.In(r, unicode.Hiragana, unicode.Katakana) {
			last = util.HiraganaRune(r)
		}
	}

	if isSmall(last) {
		last = toBigKana(last)
	}

	return last
}

func getFirstKana(s string) int32 {
	for _, char := range s {
		if char == 'ー' {
			continue
		}

		if unicode.In(char, unicode.Hiragana, unicode.Katakana) {
			return util.HiraganaRune(char)
		}
	}
	return 0
}

func isEnd(word string) bool {
	if strings.HasSuffix(word, deadEnd1) || strings.HasSuffix(word, deadEnd2) {
		return true
	}
	return false
}

func (gs *GameState) isDoubled(word string) bool {
	return gs.dbConn.CheckWordExistence(util.GetGameKey(gs.ctk), word)
}

func isJapanese(word string) bool {
	for _, char := range word {
		if !unicode.In(char, unicode.Hiragana, unicode.Katakana, unicode.Han) && char != 'ー' {
			return false
		}
	}
	return true
}

func isJapSuitable(word string) bool {
	return len(word) != 0 && isJapanese(word)
}

func (gs *GameState) isTheLastPerson(user *telebot.User) (bool, error) {
	db := gs.dbConn

	lastPlayer := db.LastPlayer(util.GetGameKey(gs.ctk))
	if db.Error != nil {
		return false, errors.New("is the last person filter error:\n" + db.Error.Error())
	}

	log.Printf("Checking if %v == %v\n", user.ID, lastPlayer)
	return user.ID == int64(lastPlayer), nil
}
