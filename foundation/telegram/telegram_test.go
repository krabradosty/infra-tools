package telegram

import (
	"encoding/json"
	"errors"
	"io"
	"io/ioutil"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

var RATELIMIT = struct {
	sync.Mutex
	M map[int]<-chan time.Time
}{
	Mutex: sync.Mutex{},
	M:     make(map[int]<-chan time.Time),
}

var BOT = FakeBot() // to make sure bot follows global rate limit
const GLOBALDELAY = 100

type messageData struct {
	ChatID    int    `json:"chat_id"`
	Text      string `json:"text"`
	ParseMode string `json:"parse_mode"`
}

func FakeBot() Bot {
	bot := NewBot("")
	bot.Tickers.DefaultDelay = (GLOBALDELAY + 5) * time.Millisecond // GLOBALDELAY + 5 instead of GLOBALDELAY to account for the delay between resetting timer and resetting ratelimit
	bot.postFunc = fakePostMessage
	return bot
}

// fake function to test ratelimit
func fakePostMessage(_, _ string, body io.Reader) (*http.Response, error) {
	dataBytes, err := ioutil.ReadAll(body)
	if err != nil {
		return nil, err
	}
	var data messageData
	err = json.Unmarshal(dataBytes, &data)
	if err != nil {
		return nil, err
	}
	RATELIMIT.Lock()
	defer RATELIMIT.Unlock()
	if RATELIMIT.M[data.ChatID] != nil {
		select {
		case <-RATELIMIT.M[data.ChatID]:
			break
		default:
			return nil, errors.New("request rate exceeded")
		}
	}
	RATELIMIT.M[data.ChatID] = time.After(GLOBALDELAY * time.Millisecond)
	return &http.Response{
		StatusCode: 200,
		Body:       http.NoBody,
	}, nil
}

func TestSendSingleMessage(t *testing.T) {
	err := BOT.SendMessage(1, "test")
	if err != nil {
		t.Errorf("Got an error from SendMessage: %v\n", err)
	}
}

func TestSendSegmentedMessage(t *testing.T) {
	err := BOT.SendMessage(1, strings.Repeat("a", 25000))
	if err != nil {
		t.Errorf("Got an error from SendMessage: %v\n", err)
	}
}

func TestSendSeveralSegmentedMessages(t *testing.T) {
	const MESSAGES = 10
	done := make(chan bool, MESSAGES)
	for i := 0; i < MESSAGES; i++ {
		go func() {
			err := BOT.SendMessage(1, strings.Repeat("a", 6000))
			if err != nil {
				t.Errorf("Got an error from SendMessage: %v\n", err)
			}
			done <- true
		}()
	}
	timeout := time.After(GLOBALDELAY * 2 * (MESSAGES + 1) * time.Millisecond)
	for i := 0; i < MESSAGES-1; i++ {
		<-done
	}
	select {
	case <-timeout:
		t.Errorf("Timeout error, sending %d messages to one chat with delay of %dms should not take more than %dms", 2*MESSAGES, GLOBALDELAY, GLOBALDELAY*(2*(MESSAGES+1)))
	case <-done:
		return
	}
}

func TestSendSeveralSegmentedMessagesToDifferentChats(t *testing.T) {
	const MESSAGES = 10
	done := make(chan bool, MESSAGES)
	for i := 0; i < MESSAGES; i++ {
		i := i
		go func() {
			err := BOT.SendMessage(i, strings.Repeat("a", 6000))
			if err != nil {
				t.Errorf("Got an error from SendMessage: %v\n", err)
			}
			done <- true
		}()
	}
	timeout := time.After(GLOBALDELAY * 4 * time.Millisecond)
	for i := 0; i < MESSAGES-1; i++ {
		<-done
	}
	select {
	case <-timeout:
		t.Errorf("Timeout error, sending 2 messages per chat to %d chats with delay of %dms should not take more than %dms", MESSAGES, GLOBALDELAY, GLOBALDELAY*4)
	case <-done:
		return
	}
}

func TestErrorsGroup(t *testing.T) {
	aBot := NewBot("")
	err := aBot.SendMessage(0, strings.Repeat("a", 5000))
	if err == nil {
		t.Error("Expected error, got nil instead")
	}
}
