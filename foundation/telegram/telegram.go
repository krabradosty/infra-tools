package telegram

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Optherium/ecs-deployer/foundation/textwrap"
	"golang.org/x/sync/errgroup"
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
	if err != nil {
		return err
	}
	if post.StatusCode != 200 {
		return errors.New("sendMessage request failed (non-200 status code)")
	}
	return nil
}

func (b Bot) sendFromChannel(chatID int, toSend chan string) error {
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
		"text":       <-toSend,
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
// This method is safe to call as a goroutine
// If several SendMessage methods are called simultaneously, the order in which messages will be sent is unspecified
func (b Bot) SendMessage(chatID int, text string) error {
	g := new(errgroup.Group)
	wrapped := textwrap.WrapString(text, 4000)
	messages := make(chan string, len(wrapped)) // to make sure messages are sent in order
	for _, message := range wrapped {
		messages <- message
		g.Go(func() error {
			return b.sendFromChannel(chatID, messages)
		})
	}
	return g.Wait()
}
