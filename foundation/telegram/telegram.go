package telegram

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Optherium/ecs-deployer/deployer/config"
	"net/http"
	"time"
)

type Bot struct {
	Config *config.TelegramConfig
}

func (bot Bot) postRequest(method string, body map[string]interface{}) error {
	jsonBody, err := json.Marshal(body)
	if err != nil {
		return err
	}
	post, err := http.Post(
		fmt.Sprintf("https://api.telegram.org/bot%s/%s", bot.Config.Token, method),
		"application/json",
		bytes.NewBuffer(jsonBody),
	)
	if err != nil {
		return err
	}
	if post.StatusCode != 200 {
		return errors.New("sendMessage request failed (non-200 status code)")
	}
	return nil
}

func (bot Bot) SendMessage(chatID int, text string) error {
	for _, message := range WrapString(text, 4000) {
		body := map[string]interface{}{
			"chat_id":    chatID,
			"text":       message,
			"parse_mode": "markdown", // support for *bold* text
		}
		err := bot.postRequest("sendMessage", body)
		if err != nil {
			return err
		}
		time.Sleep(time.Second) // https://core.telegram.org/bots/faq#my-bot-is-hitting-limits-how-do-i-avoid-this
	}
	return nil
}
