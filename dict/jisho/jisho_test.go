package jisho

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"bakalover/hikari-bot/dict"
)

// Fixtures retain the first entries from Jisho in their original order.
func fixture(t *testing.T, name string) JishoResponse {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var response JishoResponse
	if err := json.Unmarshal(data, &response); err != nil {
		t.Fatal(err)
	}
	return response
}

func TestMatch(t *testing.T) {
	for _, tc := range []struct {
		fixture, input, word, reading, definition string
		noun                                      bool
	}{
		{"tomorrow", "明日", "明日", "あした", "tomorrow", true},
		{"tomorrow", "あす", "明日", "あす", "tomorrow", true},
		{"tomorrow", "みょうにち", "明日", "みょうにち", "tomorrow", true},
		{"popularity", "人気", "人気", "にんき", "popularity", true},
		{"popularity", "ひとけ", "人気", "ひとけ", "sign of life", true},
		{"popularity", "ひとげ", "人気", "ひとげ", "sign of life", true},
		{"meal", "食事", "食事", "しょくじ", "meal (e.g. lunch, dinner)", true},
		{"meal", "しょくじ", "食事", "しょくじ", "meal (e.g. lunch, dinner)", true},
		{"attached", "附属", "附属", "ふぞく", "being attached (to)", true},
		{"ski", "スキー", "スキー", "スキー", "skiing", true},
		{"verb", "食べる", "食べる", "たべる", "", false},
		{"asu-katakana", "アス", "", "", "", false},
	} {
		t.Run(tc.input, func(t *testing.T) {
			got := fixture(t, tc.fixture).match(tc.input)
			want := dict.Match{Word: tc.word, Reading: tc.reading, IsNoun: tc.noun, Definition: tc.definition}
			if got != want {
				t.Errorf("match = %+v, want %+v", got, want)
			}
		})
	}
}

func TestRestrictedSense(t *testing.T) {
	r := fixture(t, "tomorrow")
	// Leave the noun sense restricted to あす after a non-noun sense.
	r.Data[0].Senses[0].SpeechParts = []string{"Adverb (fukushi)"}
	if got := r.match("あした"); got.IsNoun || got.Word != "明日" {
		t.Errorf("あした: %+v", got)
	}
	if got := r.match("あす"); !got.IsNoun || got.Definition != "near future" {
		t.Errorf("あす: %+v", got)
	}
}

func TestSearch(t *testing.T) {
	fixtures := map[string]string{"アス": "asu-katakana", "あす": "tomorrow", "スキー": "ski", "食べる": "verb"}
	var requests []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.URL.Query().Get("keyword")
		requests = append(requests, key)
		switch key {
		case "失敗":
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
		case "空":
			w.Write([]byte(`{"meta":{"status":200},"data":[]}`))
		default:
			http.ServeFile(w, r, filepath.Join("testdata", fixtures[key]+".json"))
		}
	}))
	defer srv.Close()
	j := Jisho{endpoint: srv.URL + "?keyword=%s"}
	for _, tc := range []struct {
		key, word, reading string
		queries            []string
		wantErr            bool
	}{
		{"アス", "明日", "あす", []string{"アス", "あす"}, false},
		{"スキー", "スキー", "スキー", []string{"スキー"}, false},
		{"食べる", "食べる", "たべる", []string{"食べる"}, false},
		{"空", "", "", []string{"空"}, false},
		{"失敗", "", "", []string{"失敗"}, true},
		{"", "", "", nil, false},
	} {
		requests = nil
		got, err := j.Search(tc.key)
		if (err != nil) != tc.wantErr || got.Word != tc.word || got.Reading != tc.reading || !slices.Equal(requests, tc.queries) {
			t.Errorf("Search(%q) = %+v, %v; requests = %v, want %v", tc.key, got, err, requests, tc.queries)
		}
	}
}
