package daemonclient

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Suren878/matrixclaw/internal/agent/todo"
	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/events"
	"github.com/Suren878/matrixclaw/internal/safego"
	"github.com/Suren878/matrixclaw/internal/transcript"
)

type LiveEvent struct {
	ID        uint64          `json:"id,omitempty"`
	Type      events.Type     `json:"type"`
	SessionID string          `json:"session_id"`
	RunID     string          `json:"run_id,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	At        time.Time       `json:"at"`
}

func (e LiveEvent) DecodeMessage() (transcript.Message, error) {
	var message transcript.Message
	err := json.Unmarshal(e.Payload, &message)
	return message, err
}

func (e LiveEvent) DecodeRun() (core.Run, error) {
	var run core.Run
	err := json.Unmarshal(e.Payload, &run)
	return run, err
}

func (e LiveEvent) DecodeTodo() (todo.List, error) {
	var list todo.List
	err := json.Unmarshal(e.Payload, &list)
	return list, err
}

func (e LiveEvent) DecodePermissionRequest() (core.PermissionRequest, error) {
	var request core.PermissionRequest
	err := json.Unmarshal(e.Payload, &request)
	return request, err
}

func (e LiveEvent) DecodePermissionNotification() (core.PermissionNotification, error) {
	var notification core.PermissionNotification
	err := json.Unmarshal(e.Payload, &notification)
	return notification, err
}

func (e LiveEvent) DecodeToolUpdate() (core.ToolUpdate, error) {
	var update core.ToolUpdate
	err := json.Unmarshal(e.Payload, &update)
	return update, err
}

func (e LiveEvent) DecodeTask() (core.Task, error) {
	var task core.Task
	err := json.Unmarshal(e.Payload, &task)
	return task, err
}

func (e LiveEvent) DecodeSessionInput() (core.SessionInput, error) {
	var input core.SessionInput
	err := json.Unmarshal(e.Payload, &input)
	return input, err
}

func (e LiveEvent) DecodeContextUsage() (core.ContextUsage, error) {
	var usage core.ContextUsage
	err := json.Unmarshal(e.Payload, &usage)
	return usage, err
}

func (e LiveEvent) DecodeRunActivity() (core.RunActivity, error) {
	var activity core.RunActivity
	err := json.Unmarshal(e.Payload, &activity)
	return activity, err
}

// SubscribeEvents streams the session's live events; it returns once the
// daemon has registered the subscription.
func (c *Client) SubscribeEvents(ctx context.Context, sessionID string) (<-chan LiveEvent, <-chan error, error) {
	httpClient := c.EventHTTPClient
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	path := c.BaseURL + "/v1/events?session_id=" + url.QueryEscape(sessionID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, nil, err
	}
	c.authorize(req)
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode >= 400 {
		defer func() { _ = resp.Body.Close() }()
		return nil, nil, decodeAPIError(resp)
	}

	events := make(chan LiveEvent, 16)
	errs := make(chan error, 1)
	safego.Go("daemonclient.readSSE", func() { readSSE(ctx, resp.Body, events, errs) })
	return events, errs, nil
}

func readSSE(ctx context.Context, body io.ReadCloser, events chan<- LiveEvent, errs chan<- error) {
	defer close(events)
	defer close(errs)
	defer func() { _ = body.Close() }()

	if !safego.Run("daemonclient.readSSE", func() {
		readSSELoop(ctx, body, events, errs)
	}) {
		select {
		case errs <- errors.New("daemon event stream reader panicked"):
		default:
		}
	}
}

func readSSELoop(ctx context.Context, body io.Reader, events chan<- LiveEvent, errs chan<- error) {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), 64*1024*1024)

	var eventType string
	var eventID uint64
	var data strings.Builder
	flush := func() {
		payload := strings.TrimSpace(data.String())
		if payload == "" || eventType == "ready" {
			eventType = ""
			eventID = 0
			data.Reset()
			return
		}
		var event LiveEvent
		if err := json.Unmarshal([]byte(payload), &event); err != nil {
			select {
			case errs <- err:
			default:
			}
			eventType = ""
			eventID = 0
			data.Reset()
			return
		}
		if event.ID == 0 {
			event.ID = eventID
		}
		select {
		case <-ctx.Done():
			return
		case events <- event:
		}
		eventType = ""
		eventID = 0
		data.Reset()
	}

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			flush()
			continue
		}
		switch {
		case strings.HasPrefix(line, "id:"):
			value := strings.TrimSpace(strings.TrimPrefix(line, "id:"))
			if value == "" {
				eventID = 0
				continue
			}
			parsed, err := strconv.ParseUint(value, 10, 64)
			if err != nil {
				select {
				case errs <- err:
				default:
				}
				continue
			}
			eventID = parsed
		case strings.HasPrefix(line, "event:"):
			eventType = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	flush()
	if err := scanner.Err(); err != nil {
		select {
		case errs <- err:
		default:
		}
	}
}

func (e LiveEvent) DecodeGoal() (core.GoalResponse, error) {
	var response core.GoalResponse
	err := json.Unmarshal(e.Payload, &response)
	return response, err
}
