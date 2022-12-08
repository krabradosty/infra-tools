// Package slack provides simple interface to send messages to Slack chats
// Webhook should be created using NewWebhook function
// More info in comments to SendMessage function
package slack

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

type Color string

const (
	ColorRed   Color = "#D63232"
	ColorGreen Color = "#36A64F"
)

type Webhook struct {
	URL      string
	postFunc func(url, contentType string, body io.Reader) (*http.Response, error) // for mocking in tests
}

func NewWebhook(URL string) Webhook {
	return Webhook{
		URL:      URL,
		postFunc: http.Post,
	}
}

func (w Webhook) postRequest(body map[string]any) error {
	jsonBody, err := json.Marshal(body)
	if err != nil {
		return err
	}
	post, err := w.postFunc(
		w.URL,
		"application/json",
		bytes.NewBuffer(jsonBody),
	)
	if err != nil {
		return err
	}
	err = post.Body.Close()
	if err != nil {
		return err
	}
	if post.StatusCode == 429 { // TooManyRequests
		waitFor, err := strconv.Atoi(post.Header.Get("Retry-After"))
		if err != nil {
			waitFor = 1 // Don't raise an error, just use 1 second as default in case something goes wrong
		}
		time.Sleep(time.Duration(waitFor) * time.Second)
		return w.postRequest(body)
	}
	if post.StatusCode != 200 {
		return fmt.Errorf("post request to webhook failed (non-200 status code - %d)", post.StatusCode)
	}
	return nil
}

// SendPayload method to send payloads to webhook
// This method is synchronous and can take an unspecified amount of time based on how many payloads you are trying to send to certain channel at the time
// This method is safe to call as a goroutine
// If several SendPayload methods are called simultaneously, the order in which messages will be sent is unspecified
func (w Webhook) SendPayload(body map[string]any) error {
	return w.postRequest(body)
}

// SendMessage method sends a plain text message to webhook
// See comments to SendPayload for more details
func (w Webhook) SendMessage(text string) error {
	body := map[string]any{
		"text": text,
	}
	return w.SendPayload(body)
}

// SendColoredMessageWithLink method sends a colored attachments with title, title link and text to webhook
// See comments to SendPayload for more details
func (w Webhook) SendColoredMessageWithLink(title, titleLink, text string, color Color) error {
	body := map[string]any{
		"text": title,
		"attachments": []map[string]any{
			{
				"color":      color,
				"title":      title,
				"title_link": titleLink,
				"text":       text,
				"fallback":   title,
			},
		},
		"parse": "full",
	}
	return w.SendPayload(body)
}

// SendColoredMessage method sends a colored attachment with title and text to webhook
// See comments to SendPayload for more details
func (w Webhook) SendColoredMessage(title, text string, color Color) error {
	return w.SendColoredMessageWithLink(title, "", text, color)
}

// SendColoredRichTextMessage method sends a colored attachment with title and rich text block to webhook
// See comments to SendPayload for more details
func (w Webhook) SendColoredRichTextMessage(title string, color Color, elements ...RichTextElement) error {
	body := map[string]any{
		"text": title,
		"attachments": []map[string]any{
			{
				"color": color,
				"blocks": []map[string]any{
					{
						"type":     "rich_text",
						"elements": elements,
					},
				},
			},
		},
	}
	return w.SendPayload(body)
}
