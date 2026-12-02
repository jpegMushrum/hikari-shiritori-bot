package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"bakalover/hikari-bot/game"
	"github.com/stretchr/testify/require"
	tele "gopkg.in/telebot.v3"
)

type handlerFunc func(*WorkerContext) error

func (h handlerFunc) Handle(c *WorkerContext) error { return h(c) }

func message(thread int, text string) tele.Context {
	bot := &tele.Bot{Me: &tele.User{Username: "shiritori"}}
	return bot.NewContext(tele.Update{Message: &tele.Message{
		Chat: &tele.Chat{ID: 1}, Sender: &tele.User{ID: 2}, ThreadID: thread, Text: text,
	}})
}

func workerCount(o *Overseer) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.workers)
}

func TestInactiveTopic(t *testing.T) {
	var handled []string
	o := NewOverseer(handlerFunc(func(c *WorkerContext) error {
		handled = append(handled, c.TeleCtx.Text())
		return nil
	}), nil, nil)
	for _, text := range []string{"/help@shiritori", "/rules", "/stop_game", "猫"} {
		o.SendMessage(message(1, text))
	}
	require.Equal(t, []string{"/help", "/rules", "/stop_game", "猫"}, handled)
	require.Zero(t, workerCount(o))
}

func TestWorkerLifecycle(t *testing.T) {
	type event struct {
		thread int
		text   string
		active bool
	}
	handled := make(chan event, 16)
	// Hold the stop handler open while the following messages are enqueued.
	release := make(chan struct{})
	defer close(release)
	o := NewOverseer(handlerFunc(func(c *WorkerContext) error {
		text := c.TeleCtx.Text()
		handled <- event{c.CTK.ThreadId, text, c.Game != nil}
		switch text {
		case StartCommand:
			c.Game = &game.GameState{}
		case "/stop_game":
			<-release
			c.Game = nil
		case "うどん":
			c.Game = nil
		}
		return nil
	}), nil, nil)
	expect := func(thread int, text string, active bool) {
		t.Helper()
		select {
		case got := <-handled:
			require.Equal(t, event{thread, text, active}, got)
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for %s", text)
		}
	}
	o.SendMessage(message(1, StartCommand))
	expect(1, StartCommand, false)
	o.SendMessage(message(1, StartCommand))
	expect(1, StartCommand, true)
	o.SendMessage(message(1, "/stop_game"))
	expect(1, "/stop_game", true)
	o.SendMessage(message(1, "猫"))
	o.SendMessage(message(1, StartCommand))
	o.SendMessage(message(1, "犬"))
	o.SendMessage(message(2, StartCommand))
	expect(2, StartCommand, false)
	require.Equal(t, 2, workerCount(o))
	release <- struct{}{}
	expect(1, "猫", false)
	expect(1, StartCommand, false)
	expect(1, "犬", true)
	for _, thread := range []int{1, 2} {
		o.SendMessage(message(thread, "うどん"))
		expect(thread, "うどん", true)
	}
	require.Eventually(t, func() bool { return workerCount(o) == 0 }, 2*time.Second, time.Millisecond)
	o.SendMessage(message(1, StartCommand))
	expect(1, StartCommand, false)
	o.SendMessage(message(1, "/stop_game"))
	expect(1, "/stop_game", true)
	release <- struct{}{}
	require.Eventually(t, func() bool { return workerCount(o) == 0 }, 2*time.Second, time.Millisecond)
}
func TestFullQueue(t *testing.T) {
	replies := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct{ Text string }
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode Telegram reply: %v", err)
		}
		replies <- payload.Text
		fmt.Fprint(w, `{"ok":true,"result":{}}`)
	}))
	defer server.Close()
	bot, err := tele.NewBot(tele.Settings{URL: server.URL, Token: "test", Offline: true})
	require.NoError(t, err)
	bot.Me = &tele.User{Username: "shiritori"}
	started := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	other := make(chan struct{})
	o := NewOverseer(handlerFunc(func(c *WorkerContext) error {
		if c.CTK.ThreadId == 2 {
			close(other)
			return nil
		}
		if c.TeleCtx.Text() == StartCommand {
			close(started)
			<-release
		}
		return nil
	}), nil, nil)
	o.SendMessage(message(1, StartCommand))
	<-started
	for i := 0; i < 10; i++ {
		o.SendMessage(message(1, "猫"))
	}
	overflow := bot.NewContext(tele.Update{Message: message(1, "犬").Message()})
	o.SendMessage(overflow)
	select {
	case reply := <-replies:
		require.Equal(t, QueueFull, reply)
	case <-time.After(time.Second):
		t.Fatal("missing queue-full reply")
	}
	o.SendMessage(message(2, StartCommand))
	select {
	case <-other:
	case <-time.After(time.Second):
		t.Fatal("full queue blocked another topic")
	}
}
