package dao

import (
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"time"

	_ "github.com/lib/pq"
)

//go:embed schema.sql
var schema string

type GameKey struct {
	ChatID   int64
	ThreadID int
}

type Word struct {
	Word, Kana string
	UserID     int64
}

type Player struct {
	UserID              int64
	Username, FirstName string
	Score               int64
}

type DBConnection struct{ db *sql.DB }

func NewConnection(dsn string) (*DBConnection, error) {
	pool, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, err
	}
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			time.Sleep(2 * time.Second)
		}
		if err = pool.Ping(); err == nil {
			return &DBConnection{db: pool}, nil
		}
	}
	pool.Close()
	return nil, fmt.Errorf("connect to PostgreSQL: %w", err)
}

func (db *DBConnection) Close() error { return db.db.Close() }

func (db *DBConnection) transaction(fn func(*sql.Tx) error) error {
	tx, err := db.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (db *DBConnection) Init() error {
	return db.transaction(func(tx *sql.Tx) error {
		// Serialize schema upgrades when two bot instances start together.
		if _, err := tx.Exec("SELECT pg_advisory_xact_lock(17426309)"); err != nil {
			return err
		}
		_, err := tx.Exec(schema)
		return err
	})
}

// Game writes share one transaction lock per topic, including round cleanup.
func (db *DBConnection) gameTransaction(key GameKey, fn func(*sql.Tx) error) error {
	return db.transaction(func(tx *sql.Tx) error {
		if _, err := tx.Exec("SELECT pg_advisory_xact_lock(hashint8($1),hashint8($2))", key.ChatID, key.ThreadID); err != nil {
			return err
		}
		return fn(tx)
	})
}

func clearGame(tx *sql.Tx, key GameKey) error {
	if _, err := tx.Exec("DELETE FROM words WHERE chat_id=$1 AND thread_id=$2", key.ChatID, key.ThreadID); err != nil {
		return err
	}
	_, err := tx.Exec("DELETE FROM players WHERE chat_id=$1 AND thread_id=$2", key.ChatID, key.ThreadID)
	return err
}

func (db *DBConnection) StartGame(key GameKey, kana string) error {
	return db.gameTransaction(key, func(tx *sql.Tx) error {
		if err := clearGame(tx, key); err != nil {
			return err
		}
		_, err := tx.Exec("INSERT INTO words (chat_id, thread_id, word, kana, user_id) VALUES ($1,$2,$3,$3,0)", key.ChatID, key.ThreadID, kana)
		return err
	})
}

func (db *DBConnection) FinishGame(key GameKey) ([]Player, error) {
	var players []Player
	err := db.gameTransaction(key, func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT user_id, COALESCE(first_name, ''), score FROM players
            WHERE chat_id = $1 AND thread_id = $2 ORDER BY score DESC, user_id`, key.ChatID, key.ThreadID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p Player
			if err := rows.Scan(&p.UserID, &p.FirstName, &p.Score); err != nil {
				return err
			}
			players = append(players, p)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		return clearGame(tx, key)
	})
	if err != nil {
		return nil, err
	}
	return players, nil
}

func (db *DBConnection) LastWord(key GameKey) (Word, error) {
	var w Word
	err := db.db.QueryRow(`SELECT word, kana, user_id FROM words
        WHERE chat_id = $1 AND thread_id = $2 ORDER BY id DESC LIMIT 1`, key.ChatID, key.ThreadID).Scan(&w.Word, &w.Kana, &w.UserID)
	if errors.Is(err, sql.ErrNoRows) {
		return Word{}, nil
	}
	return w, err
}

const wordExistsSQL = "SELECT EXISTS(SELECT FROM words WHERE chat_id=$1 AND thread_id=$2 AND word=$3)"

func (db *DBConnection) WordExists(key GameKey, word string) (bool, error) {
	var exists bool
	err := db.db.QueryRow(wordExistsSQL, key.ChatID, key.ThreadID, word).Scan(&exists)
	return exists, err
}

const savePlayerSQL = `INSERT INTO players (chat_id,thread_id,user_id,username,first_name,score)
    VALUES ($1,$2,$3,$4,$5,$6)
    ON CONFLICT (chat_id,thread_id,user_id) DO UPDATE SET
        username=EXCLUDED.username, first_name=EXCLUDED.first_name,
        score=players.score + EXCLUDED.score`

func (db *DBConnection) RegisterPlayer(key GameKey, p Player) error {
	return db.gameTransaction(key, func(tx *sql.Tx) error {
		_, err := tx.Exec(savePlayerSQL, key.ChatID, key.ThreadID, p.UserID, p.Username, p.FirstName, 0)
		return err
	})
}

var ErrRepeatedWord = errors.New("word already played")

func (db *DBConnection) RecordMove(key GameKey, p Player, word, kana string) error {
	return db.gameTransaction(key, func(tx *sql.Tx) error {
		var exists bool
		if err := tx.QueryRow(wordExistsSQL, key.ChatID, key.ThreadID, word).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return ErrRepeatedWord
		}
		if _, err := tx.Exec(`INSERT INTO words (chat_id, thread_id, user_id, username, word, kana)
            VALUES ($1, $2, $3, $4, $5, $6)`, key.ChatID, key.ThreadID, p.UserID, p.Username, word, kana); err != nil {
			return err
		}
		_, err := tx.Exec(savePlayerSQL, key.ChatID, key.ThreadID, p.UserID, p.Username, p.FirstName, 1)
		return err
	})
}
