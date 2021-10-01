// Package telegram provides simple interface to send messages to telegram chats
// Preferred way to create bots is using NewBot constructor instead of Bot struct directly
// SendMessage is concurrency-friendly and can be used as goroutine without any issues, but
// There should only be one instance of Bot per token created at time in program
// This is very important as every Bot holds its own rate limiter and running several Bot instances
// with one token will lead to exceeding rate limit and unexpected results
package telegram

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Optherium/ecs-deployer/foundation/textwrap"
	"io"
	"net/http"
	"sync"
	"time"
)

type TickerMap struct {
	sync.Mutex
	M            map[int]*time.Ticker // https://core.telegram.org/bots/faq#my-bot-is-hitting-limits-how-do-i-avoid-this
	DefaultDelay time.Duration
}

// Bot struct should only be used for higher customization level and only in case you know exactly what you are doing
// package does not provide separate error handling for cases when Bot was created directly and incorrectly
type Bot struct {
	Token    string
	Tickers  *TickerMap
	postFunc func(url, contentType string, body io.Reader) (*http.Response, error)
}

// NewBot - preferred way to create Bot, as it automatically sets a ticker map and post function
// Сreating Bot directly without setting Tickers will result in panic
func NewBot(token string) Bot {
	return Bot{
		Token: token,
		Tickers: &TickerMap{
			Mutex:        sync.Mutex{},
			M:            make(map[int]*time.Ticker),
			DefaultDelay: time.Second,
		},
		postFunc: http.Post,
	}
}

func (b Bot) postRequest(method string, body map[string]interface{}) error {
	jsonBody, err := json.Marshal(body)
	if err != nil {
		return err
	}
	post, err := b.postFunc(
		fmt.Sprintf("https://api.telegram.org/bot%s/%s", b.Token, method),
		"application/json",
		bytes.NewBuffer(jsonBody),
	)
	_ = post.Body.Close()
	if err != nil {
		return err
	}
	if post.StatusCode != 200 {
		return errors.New("sendMessage request failed (non-200 status code)")
	}
	return nil
}

func (b Bot) sendSegment(chatID int, segment string) error {
	var skipTick bool // in case it is the first message for chatID
	b.Tickers.Lock()
	ticker := b.Tickers.M[chatID]
	if ticker == nil {
		b.Tickers.M[chatID] = time.NewTicker(b.Tickers.DefaultDelay)
		skipTick = true
	}
	b.Tickers.Unlock()
	body := map[string]interface{}{
		"chat_id":    chatID,
		"text":       segment,
		"parse_mode": "markdown", // support for *bold* text
	}
	if !skipTick {
		b.Tickers.Lock()
		<-b.Tickers.M[chatID].C
		b.Tickers.Unlock()
	}
	return b.postRequest("sendMessage", body)
}

// SendMessage method to send messages to certain chat ID. Messages are automatically broken into pieces of 4000 characters maximum
// This method is synchronous and can take an unspecified amount of time based on how many messages you are trying to send to certain channel at the time
// This method is safe to call as a goroutine provided only one instance of Bot is calling all of them
// If several SendMessage methods are called simultaneously, the order in which messages will be sent is unspecified
func (b Bot) SendMessage(chatID int, text string) error {
	wrapped := textwrap.WrapString(text, 4000)
	errs := make([]error, 0, len(wrapped))
	for _, message := range wrapped {
		err := b.sendSegment(chatID, message)
		if err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) == 0 {
		return nil
	}
	var res string
	for _, err := range errs {
		res += fmt.Sprintf("Error while sending telegram message: %v\n", err)
	}
	return errors.New(res)
}
