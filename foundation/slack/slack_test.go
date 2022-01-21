package slack

import (
	"encoding/json"
	"fmt"
	"io"
	"io/ioutil"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"
)

var RATELIMIT = struct {
	sync.Mutex
	M map[string]<-chan time.Time
}{
	Mutex: sync.Mutex{},
	M:     make(map[string]<-chan time.Time),
}

var WEBHOOK = FakeWebhook("default") // to make sure webhook follows global rate limit
const GLOBALDELAY = 1000

type messageData struct {
	Text string `json:"text"`
}

func FakeWebhook(url string) Webhook {
	webhook := Webhook{
		URL:      url,
		postFunc: fakePostMessage,
	}
	return webhook
}

// fake function to test ratelimit
func fakePostMessage(url string, _ string, body io.Reader) (*http.Response, error) {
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
	if RATELIMIT.M[url] != nil {
		select {
		case <-RATELIMIT.M[url]:
			break
		default:
			return &http.Response{
				StatusCode: 429,
				Body:       http.NoBody,
				Header: map[string][]string{
					"Retry-After": {
						strconv.Itoa(GLOBALDELAY / 1000),
					},
				},
			}, nil
		}
	}
	RATELIMIT.M[url] = time.After(GLOBALDELAY * time.Millisecond)
	return &http.Response{
		StatusCode: 200,
		Body:       http.NoBody,
	}, nil
}

func TestSendSingleMessage(t *testing.T) {
	err := WEBHOOK.SendMessage("test")
	if err != nil {
		t.Errorf("Got an error from SendMessage: %v\n", err)
	}
}

func TestSendSeveralMessages(t *testing.T) {
	const MESSAGES = 10
	done := make(chan bool, MESSAGES)
	for i := 0; i < MESSAGES; i++ {
		go func() {
			err := WEBHOOK.SendMessage("test")
			if err != nil {
				t.Errorf("Got an error from SendMessage: %v\n", err)
			}
			done <- true
		}()
	}
	timeout := time.After(GLOBALDELAY * (MESSAGES + 2) * time.Millisecond)
	for i := 0; i < MESSAGES-1; i++ {
		<-done
	}
	select {
	case <-timeout:
		t.Errorf("Timeout error, sending %d messages to one chat with delay of %dms should not take more than %dms", MESSAGES, GLOBALDELAY, GLOBALDELAY*(MESSAGES+2))
	case <-done:
		return
	}
}

func TestSendSeveralMessagesToDifferentWebhooks(t *testing.T) {
	const MESSAGES = 4
	done := make(chan bool, MESSAGES)
	for i := 0; i < MESSAGES; i++ {
		i := i
		go func() {
			webhook := FakeWebhook(fmt.Sprintf("test%d", i))
			err := webhook.SendMessage("test1")
			if err != nil {
				t.Errorf("Got an error from SendMessage: %v\n", err)
			}
			err = webhook.SendMessage("test2")
			if err != nil {
				t.Errorf("Got an error from SendMessage: %v\n", err)
			}
			done <- true
		}()
	}
	timeout := time.After(GLOBALDELAY * 2 * time.Millisecond)
	for i := 0; i < MESSAGES-1; i++ {
		<-done
	}
	select {
	case <-timeout:
		t.Errorf("Timeout error, sending 2 message per chat to %d chats with delay of %dms should not take more than %dms", MESSAGES, GLOBALDELAY, GLOBALDELAY*2)
	case <-done:
		return
	}
}
