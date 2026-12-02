package jisho

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"bakalover/hikari-bot/dict"
)

const (
	JishoUrl   = "https://jisho.org/api/v1/search/words?keyword=%s"
	MaxRetries = 3
	RetryDelay = 2 * time.Second
)

type Jisho struct{ endpoint string }

func NewJisho() *Jisho { return &Jisho{} }

func (j *Jisho) Search(key string) (dict.Match, error) {
	if key == "" {
		return dict.Match{}, nil
	}
	match, err := j.lookup(key)
	if err != nil || match.Word != "" {
		return match, err
	}
	if hiragana := normalizedReading(key); hiragana != "" && hiragana != key {
		return j.lookup(hiragana)
	}
	return match, nil
}

func (j *Jisho) lookup(key string) (dict.Match, error) {
	for attempt := 1; ; attempt++ {
		jr, err := j.searchAttempt(key)
		if err == nil {
			return jr.match(key), nil
		}
		netErr, ok := err.(interface{ Timeout() bool })
		if !ok || !netErr.Timeout() || attempt >= MaxRetries {
			return dict.Match{}, err
		}
		time.Sleep(RetryDelay)
	}
}

func (j *Jisho) searchAttempt(key string) (JishoResponse, error) {
	var jr JishoResponse
	endpoint := j.endpoint
	if endpoint == "" {
		endpoint = JishoUrl
	}
	resp, err := http.Get(fmt.Sprintf(endpoint, url.QueryEscape(key)))
	if err != nil {
		return jr, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return jr, fmt.Errorf("Jisho HTTP status: %s", resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(&jr); err != nil {
		return jr, err
	}
	if jr.Meta.Status != http.StatusOK {
		return jr, fmt.Errorf("Jisho response status: %d", jr.Meta.Status)
	}
	return jr, nil
}

func (j *Jisho) Repr() string { return "Jisho" }
