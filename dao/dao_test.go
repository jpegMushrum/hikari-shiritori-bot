package dao

import (
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// HIKARI_TEST_DATABASE_URL must allow creation of an isolated test schema.
func testDB(t *testing.T) *DBConnection {
	t.Helper()
	raw := os.Getenv("HIKARI_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("set HIKARI_TEST_DATABASE_URL to run PostgreSQL tests")
	}
	u, err := url.Parse(raw)
	require.NoError(t, err)
	admin, err := NewConnection(raw)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, admin.Close()) })
	name := fmt.Sprintf("hikari_test_%d", time.Now().UnixNano())
	_, err = admin.db.Exec("CREATE SCHEMA " + name)
	require.NoError(t, err)
	t.Cleanup(func() { _, err := admin.db.Exec("DROP SCHEMA " + name + " CASCADE"); require.NoError(t, err) })
	q := u.Query()
	q.Set("search_path", name)
	u.RawQuery = q.Encode()
	db, err := NewConnection(u.String())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return db
}

func TestRoundScores(t *testing.T) {
	db := testDB(t)
	require.NoError(t, db.Init())
	a, b := GameKey{-10, 1}, GameKey{-10, 2}
	alice, bob := Player{UserID: 1, FirstName: "Alice"}, Player{UserID: 2, FirstName: "Bob"}
	require.NoError(t, db.StartGame(a, "か"))
	require.NoError(t, db.StartGame(b, "か"))
	require.NoError(t, db.RecordMove(a, alice, "貝", "かい"))
	require.NoError(t, db.RecordMove(a, bob, "犬", "いぬ"))
	alice.Username = "new_tag"
	require.NoError(t, db.RecordMove(a, alice, "布", "ぬの"))
	require.NoError(t, db.RecordMove(b, alice, "貝", "かい"))
	require.NoError(t, db.RegisterPlayer(b, bob))
	var username string
	require.NoError(t, db.db.QueryRow("SELECT username FROM players WHERE thread_id=1 AND user_id=1").Scan(&username))
	require.Equal(t, "new_tag", username)
	players, err := db.FinishGame(a)
	require.NoError(t, err)
	require.Len(t, players, 2)
	require.Equal(t, int64(2), players[0].Score)
	require.Equal(t, alice.UserID, players[0].UserID)
	require.Equal(t, int64(1), players[1].Score)
	require.Equal(t, bob.UserID, players[1].UserID)
	last, err := db.LastWord(a)
	require.NoError(t, err)
	require.Empty(t, last)
	players, err = db.FinishGame(b)
	require.NoError(t, err)
	require.Len(t, players, 2)
	require.Equal(t, int64(1), players[0].Score)
	require.Zero(t, players[1].Score)
}

func TestAtomicMove(t *testing.T) {
	db := testDB(t)
	require.NoError(t, db.Init())
	key := GameKey{1, 1}
	require.NoError(t, db.StartGame(key, "あ"))
	_, err := db.db.Exec("ALTER TABLE players ADD CHECK (user_id > 0)")
	require.NoError(t, err)
	require.Error(t, db.RecordMove(key, Player{UserID: -1}, "明日", "あす"))
	exists, err := db.WordExists(key, "明日")
	require.NoError(t, err)
	require.False(t, exists)

	done := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { done <- db.RecordMove(key, Player{UserID: 42}, "明日", "あす") }()
	}
	first, second := <-done, <-done
	if first != nil {
		first, second = second, first
	}
	require.NoError(t, first)
	require.ErrorIs(t, second, ErrRepeatedWord)
	players, err := db.FinishGame(key)
	require.NoError(t, err)
	require.Len(t, players, 1)
	require.Equal(t, int64(1), players[0].Score)
}

func TestLegacyMigration(t *testing.T) {
	db := testDB(t)
	_, err := db.db.Exec(`
        CREATE TABLE players (id bigserial PRIMARY KEY, chat_id bigint NOT NULL,thread_id bigint NOT NULL,
            username text,first_name text,score bigint);
        CREATE TABLE words (id bigserial PRIMARY KEY, chat_id bigint NOT NULL,thread_id bigint NOT NULL,
            user_id bigint, username text,word text,kana text);
        INSERT INTO players VALUES (10,1,1,'','Alice',2),(30,1,1,'','Carol',0);
        INSERT INTO words (chat_id,thread_id,user_id,username,word,kana) VALUES
            (1,1,0,'DUMMY_USER','か','か'),(1,1,10,'','貝','かい'),
            (1,1,20,'','犬','いぬ'),(1,2,10,'','木','き');
    `)
	require.NoError(t, err)
	require.NoError(t, db.Init())
	require.NoError(t, db.Init())
	last, err := db.LastWord(GameKey{1, 1})
	require.NoError(t, err)
	require.Equal(t, "犬", last.Word)
	players, err := db.FinishGame(GameKey{1, 1})
	require.NoError(t, err)
	require.Equal(t, []Player{{UserID: 10, FirstName: "Alice", Score: 1}, {UserID: 20, FirstName: "20", Score: 1}, {UserID: 30, FirstName: "Carol"}}, players)
	players, err = db.FinishGame(GameKey{1, 2})
	require.NoError(t, err)
	require.Len(t, players, 1)
	require.Equal(t, int64(10), players[0].UserID)
	require.Equal(t, int64(1), players[0].Score)
}

func TestRoundRollback(t *testing.T) {
	db := testDB(t)
	require.NoError(t, db.Init())
	key := GameKey{1, 1}
	require.NoError(t, db.StartGame(key, "か"))
	require.NoError(t, db.RecordMove(key, Player{UserID: 1}, "貝", "かい"))

	// Reject the new seed after both tables have been cleared.
	_, err := db.db.Exec("ALTER TABLE words ADD CHECK (word <> '')")
	require.NoError(t, err)
	require.Error(t, db.StartGame(key, ""))
	// Hold a reference to the player so the second delete fails at round end.
	_, err = db.db.Exec(`CREATE TABLE player_refs (
        chat_id bigint, thread_id bigint, user_id bigint,
        FOREIGN KEY (chat_id, thread_id, user_id) REFERENCES players
    ); INSERT INTO player_refs VALUES (1, 1, 1)`)
	require.NoError(t, err)
	players, err := db.FinishGame(key)
	require.Error(t, err)
	require.Nil(t, players)
	last, err := db.LastWord(key)
	require.NoError(t, err)
	require.Equal(t, "貝", last.Word)

	_, err = db.db.Exec("DELETE FROM player_refs")
	require.NoError(t, err)
	players, err = db.FinishGame(key)
	require.NoError(t, err)
	require.Len(t, players, 1)
	require.Equal(t, int64(1), players[0].Score)
}
