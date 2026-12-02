package util

import (
	"fmt"
	"regexp"
	"strings"

	tele "gopkg.in/telebot.v3"
)

func Reply(c tele.Context, what string) {
	c.Bot().Reply(c.Message(), what)
}

func TextWithoutMention(ctx tele.Context) string {
	bot := ctx.Bot()
	text := ctx.Text()

	re := regexp.MustCompile(fmt.Sprintf(`@%s`, regexp.QuoteMeta(bot.Me.Username)))
	return strings.TrimSpace(re.ReplaceAllString(text, ""))
}
