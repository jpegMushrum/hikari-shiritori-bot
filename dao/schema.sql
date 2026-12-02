CREATE TABLE IF NOT EXISTS words (
    id bigserial PRIMARY KEY,
    chat_id bigint NOT NULL, thread_id bigint NOT NULL,
    word text NOT NULL, kana text NOT NULL, username text, user_id bigint NOT NULL
);
CREATE INDEX IF NOT EXISTS words_game_word ON words(chat_id, thread_id, word);
CREATE INDEX IF NOT EXISTS words_game_turn ON words(chat_id, thread_id, id);

CREATE TABLE IF NOT EXISTS players (
    chat_id bigint NOT NULL, thread_id bigint NOT NULL, user_id bigint NOT NULL,
    username text, first_name text, score bigint NOT NULL DEFAULT 0,
    PRIMARY KEY (chat_id, thread_id, user_id)
);

-- The old GORM schema used the Telegram ID alone as players.id.
DO $migration$
BEGIN
    IF EXISTS (SELECT FROM pg_attribute WHERE attrelid = 'players'::regclass
               AND attname = 'id' AND NOT attisdropped) THEN
        ALTER TABLE players RENAME COLUMN id TO user_id;
        ALTER TABLE players ALTER COLUMN user_id DROP DEFAULT;
        ALTER TABLE players DROP CONSTRAINT players_pkey,
            ADD PRIMARY KEY (chat_id, thread_id, user_id);

        -- The old score update used username. Recover each player's points
        -- from accepted moves, including users missing from the old roster.
        UPDATE players SET score = 0;
        INSERT INTO players (chat_id, thread_id, user_id, username, first_name, score)
        SELECT DISTINCT ON (chat_id, thread_id, user_id)
            chat_id, thread_id, user_id, username, COALESCE(NULLIF(username, ''), user_id::text),
            count(*) OVER (PARTITION BY chat_id, thread_id, user_id)
        FROM words WHERE user_id <> 0
        ORDER BY chat_id, thread_id, user_id, id DESC
        ON CONFLICT (chat_id, thread_id, user_id) DO UPDATE SET score = EXCLUDED.score;
    END IF;
END
$migration$;
