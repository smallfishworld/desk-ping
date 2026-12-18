package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/coder/websocket"
)

type notice struct {
	ID        string
	App       string
	Title     string
	Body      string
	URL       string
	Level     string
	Priority  string
	ExpiresAt int64
	Received  time.Time
	Displayed func()
}

func (n notice) sticky() bool {
	return n.Level == "error" || n.Priority == "high" || n.Priority == "critical"
}
func (n notice) expired() bool { return n.ExpiresAt > 0 && time.Now().UnixMilli() >= n.ExpiresAt }

type hooks struct {
	status func(string)
	notify func(notice)
}

type client struct {
	cfg     config
	user    string
	machine string
	ui      hooks
}

func (c *client) run(ctx context.Context) {
	if !c.cfg.valid() {
		c.ui.status("未配置有效的网关地址")
		return
	}
	delay := time.Second
	for ctx.Err() == nil {
		c.ui.status("正在连接 " + c.cfg.Host)
		start := time.Now()
		_ = c.session(ctx)
		if ctx.Err() != nil {
			return
		}
		if time.Since(start) > 15*time.Second {
			delay = time.Second
		}
		c.ui.status("连接断开，正在重试")
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
			delay = min(delay*2, 60*time.Second)
		}
	}
}

func dial(ctx context.Context, cfg config) (*websocket.Conn, error) {
	timeout, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(timeout, cfg.wsURL(), &websocket.DialOptions{HTTPClient: httpClient(cfg)})
	if err == nil {
		conn.SetReadLimit(64 << 10)
	}
	return conn, err
}

func writeFrame(ctx context.Context, conn *websocket.Conn, msg map[string]any) error {
	timeout, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	msg["v"] = 1
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return conn.Write(timeout, websocket.MessageText, data)
}

func (c *client) session(ctx context.Context) error {
	conn, err := dial(ctx, c.cfg)
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	if err := writeFrame(ctx, conn, map[string]any{
		"type": "register", "username": c.user, "machine": c.machine, "platform": "windows",
		"agentVersion": "native-preview",
	}); err != nil {
		return err
	}

	handshake, finish := context.WithTimeout(ctx, 12*time.Second)
	kind, data, err := conn.Read(handshake)
	finish()
	if err != nil {
		return err
	}
	var registration struct {
		Type            string
		V, HeartbeatSec int
	}
	if kind != websocket.MessageText || json.Unmarshal(data, &registration) != nil || registration.Type != "registered" ||
		registration.V != 1 || registration.HeartbeatSec < 1 || registration.HeartbeatSec > 86400 {
		return errors.New("invalid gateway registration")
	}
	c.ui.status("已连接 " + c.cfg.Host + "（HTTP 未加密）")

	type frame struct {
		data []byte
		err  error
	}
	incoming := make(chan frame, 1)
	acks := make(chan string, 128)
	readTimeout := time.Duration(registration.HeartbeatSec) * 2500 * time.Millisecond
	go func() {
		for {
			live, stop := context.WithTimeout(ctx, readTimeout)
			kind, raw, err := conn.Read(live)
			stop()
			if err == nil && kind != websocket.MessageText {
				err = errors.New("invalid message type")
			}
			select {
			case incoming <- frame{raw, err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case id := <-acks:
			if err := writeFrame(ctx, conn, map[string]any{"type": "ack", "id": id}); err != nil {
				return err
			}
		case wire := <-incoming:
			if wire.err != nil {
				return wire.err
			}
			var msg struct {
				notice
				V    int
				Type string
			}
			if json.Unmarshal(wire.data, &msg) != nil || msg.V != 1 {
				return errors.New("invalid DeskPing frame")
			}
			switch msg.Type {
			case "ping":
				if err := writeFrame(ctx, conn, map[string]any{"type": "pong"}); err != nil {
					return err
				}
			case "notify":
				n := msg.notice
				if n.ID == "" || n.Title == "" || n.expired() {
					continue
				}
				n.URL = reportURL(n.URL)
				n.Received = time.Now()
				n.Displayed = func() {
					select {
					case acks <- n.ID:
					case <-ctx.Done():
					default:
						cancel() // Restore delivery on reconnect without blocking the UI thread.
					}
				}
				c.ui.notify(n)
			}
		}
	}
}

func configError(err error) string {
	return fmt.Sprintf("配置加载失败：%s", err)
}
