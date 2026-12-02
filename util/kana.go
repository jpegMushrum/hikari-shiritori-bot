package util

import "strings"

// HiraganaRune folds full-width katakana with a hiragana counterpart.
func HiraganaRune(r rune) rune {
	if r >= 'ァ' && r <= 'ヶ' || r == 'ヽ' || r == 'ヾ' {
		return r - ('ア' - 'あ')
	}
	return r
}

func Hiragana(s string) string {
	return strings.Map(HiraganaRune, s)
}
