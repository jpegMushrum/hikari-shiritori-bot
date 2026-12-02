package controller

import (
	"log"
	"sync"

	"bakalover/hikari-bot/dao"
	"bakalover/hikari-bot/dict"
	"bakalover/hikari-bot/game"
	"bakalover/hikari-bot/util"
	tele "gopkg.in/telebot.v3"
)

const StartCommand = "/start_game"

type WorkerContext struct {
	CTK     util.ChatThreadKey
	TeleCtx tele.Context
	Game    *game.GameState
	Dicts   []dict.Dictionary
	db      *dao.DBConnection
	dsn     string
}

type Overseer struct {
	handler Handler
	workers map[util.ChatThreadKey]chan tele.Context
	dicts   []dict.Dictionary
	dsn     string
	mu      sync.Mutex
}

func NewOverseer(handler Handler, dicts []dict.Dictionary, dsn string) *Overseer {
	return &Overseer{handler: handler, dicts: dicts, dsn: dsn, workers: make(map[util.ChatThreadKey]chan tele.Context)}
}

func (o *Overseer) handle(c *WorkerContext) {
	if err := o.handler.Handle(c); err != nil {
		util.Reply(c.TeleCtx, CallAdmin)
		log.Printf("handle game message: %v", err)
	}
}

func (o *Overseer) SendMessage(ctx tele.Context) {
	ctx.Message().Text = util.TextWithoutMention(ctx)
	key := util.GetCTK(ctx)
	switch ctx.Text() {
	case "/help", "/rules":
		o.handle(&WorkerContext{CTK: key, TeleCtx: ctx})
		return
	}

	o.mu.Lock()
	queue := o.workers[key]
	if queue == nil {
		if ctx.Text() != StartCommand {
			o.mu.Unlock()
			o.handle(&WorkerContext{CTK: key, TeleCtx: ctx})
			return
		}
		queue = make(chan tele.Context, 10)
		o.workers[key] = queue
		go o.run(key, queue)
	}
	select {
	case queue <- ctx:
		o.mu.Unlock()
	default:
		o.mu.Unlock()
		util.Reply(ctx, QueueFull)
	}
}

func (o *Overseer) run(key util.ChatThreadKey, queue <-chan tele.Context) {
	c := WorkerContext{CTK: key, Dicts: o.dicts, dsn: o.dsn}
	for {
		c.TeleCtx = <-queue
		o.handle(&c)
		if c.Game != nil {
			continue
		}

		// SendMessage holds the same lock while enqueueing. Every accepted
		// message is either drained here or delivered to a new worker.
		o.mu.Lock()
		idle := len(queue) == 0
		if idle {
			delete(o.workers, key)
		}
		o.mu.Unlock()
		if idle {
			if c.db != nil {
				if err := c.db.Close(); err != nil {
					log.Printf("close game database: %v", err)
				}
			}
			return
		}
	}
}
