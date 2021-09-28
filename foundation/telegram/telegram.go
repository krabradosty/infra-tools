package telegram

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Optherium/ecs-deployer/deployer/config"
	"net/http"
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

func (bot Bot) SendMessage(chatID int, message string) error {
	body := map[string]interface{}{
		"chat_id":    chatID,
		"text":       message,
		"parse_mode": "markdown", // support for *bold* text
	}
	return bot.postRequest("sendMessage", body)
}
