package jisho

import (
	"slices"
	"unicode"

	"bakalover/hikari-bot/dict"
	"bakalover/hikari-bot/util"
)

type Japanese struct {
	Reading string `json:"reading"`
	Word    string `json:"word"`
}

type Sense struct {
	SpeechParts  []string `json:"parts_of_speech"`
	EnglishDef   []string `json:"english_definitions"`
	Restrictions []string `json:"restrictions"`
}

type JishoResponse struct {
	Meta struct {
		Status int `json:"status"`
	} `json:"meta"`
	Data []struct {
		Japanese []Japanese `json:"japanese"`
		Senses   []Sense    `json:"senses"`
	} `json:"data"`
}

// A mixed kanji/kana spelling is matched literally, even if it contains katakana.
func normalizedReading(key string) string {
	for _, r := range key {
		if r != 'ー' && !unicode.In(r, unicode.Hiragana, unicode.Katakana) {
			return ""
		}
	}
	return util.Hiragana(key)
}

func (form Japanese) matches(key, reading string) bool {
	if form.Reading == "" {
		return false
	}
	if reading != "" {
		return reading == util.Hiragana(form.Reading)
	}
	return key != "" && key == form.Word
}

func (s Sense) nounFor(form Japanese) bool {
	if !slices.Contains(s.SpeechParts, "Noun") {
		return false
	}
	return len(s.Restrictions) == 0 || slices.Contains(s.Restrictions, form.Word) || slices.Contains(s.Restrictions, form.Reading)
}

func (r JishoResponse) match(key string) dict.Match {
	reading := normalizedReading(key)
	var firstExact dict.Match
	for _, entry := range r.Data {
		for _, form := range entry.Japanese {
			if !form.matches(key, reading) {
				continue
			}
			match := dict.Match{Word: form.Word, Reading: form.Reading}
			if match.Word == "" {
				match.Word = form.Reading
			}
			if firstExact.Word == "" {
				firstExact = match
			}
			for _, sense := range entry.Senses {
				if !sense.nounFor(form) {
					continue
				}
				match.IsNoun = true
				if len(sense.EnglishDef) > 0 {
					match.Definition = sense.EnglishDef[0]
				}
				return match
			}
		}
	}
	return firstExact
}
