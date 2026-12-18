package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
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
	prefs  func(settings)
}

type client struct {
	cfg     config
	path    string
	state   string
	user    string
	machine string
	ui      hooks
}

var migrated = errors.New("gateway address changed")

func (c *client) run(ctx context.Context) {
	if !c.cfg.valid() {
		c.ui.status("未配置有效的网关地址")
		return
	}
	delay := time.Second
	failures := 0
	for ctx.Err() == nil {
		c.ui.status("正在连接 " + c.cfg.Host)
		start := time.Now()
		err := c.session(ctx)
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, migrated) {
			delay, failures = time.Second, 0
			continue
		}
		if time.Since(start) > 15*time.Second {
			failures, delay = 0, time.Second
		}
		failures++
		if err != nil && strings.Contains(err.Error(), "certificate") {
			c.ui.status("证书校验失败，未接收通知")
		} else {
			c.ui.status("连接断开，正在重试")
		}
		if failures >= 5 {
			failures = 0
			c.tryDiscovery(ctx)
		}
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
		"agentVersion": "native-preview", "notificationPolicy": c.cfg.canManage() && c.state != "",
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
	c.ui.prefs(effectivePolicy(c.cfg, c.state))
	suffix := ""
	if !c.cfg.TLS {
		suffix = "（HTTP 明文测试）"
	}
	c.ui.status("已连接 " + c.cfg.Host + suffix)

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

	policyRevision := 0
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
				V              int
				Type, Host     string
				Port, Revision int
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
				if c.cfg.TLS {
					n.URL = reportURL(n.URL)
				} else {
					n.URL = ""
				}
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
			case "notificationPolicy":
				if msg.Revision < policyRevision {
					continue
				}
				updated, version, err := applyPolicy(c.cfg, c.state, wire.data)
				if err != nil {
					continue
				}
				policyRevision = version
				c.ui.prefs(updated)
				if err := writeFrame(ctx, conn, map[string]any{"type": "notificationPolicyAck", "revision": version}); err != nil {
					return err
				}
			case "migrate":
				if c.cfg.TLS && c.switchEndpoint(ctx, msg.Host, msg.Port) {
					return migrated
				}
			}
		}
	}
}

func (c *client) switchEndpoint(ctx context.Context, host string, port int) bool {
	candidate := c.cfg
	candidate.Host, candidate.Port = host, port
	if !candidate.valid() || !candidate.TLS || candidate.wsURL() == c.cfg.wsURL() {
		return false
	}
	probe, err := dial(ctx, candidate)
	if err != nil {
		return false
	}
	probe.CloseNow()
	// Do not switch across restart unless the already verified target was saved.
	if writePrivateJSON(c.path, candidate) != nil {
		return false
	}
	c.cfg = candidate
	c.ui.prefs(effectivePolicy(c.cfg, c.state))
	return true
}

func (c *client) tryDiscovery(ctx context.Context) {
	if !c.cfg.TLS || !validPin(c.cfg.Fingerprint) || c.cfg.DiscoveryPort == 0 {
		return
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero})
	if err != nil {
		return
	}
	defer conn.Close()
	if enableBroadcast(conn) != nil {
		return
	}
	deadline := time.Now().Add(2 * time.Second)
	conn.SetDeadline(deadline)
	if _, err := conn.WriteToUDP([]byte("DESKPING_DISCOVER v1"),
		&net.UDPAddr{IP: net.IPv4bcast, Port: c.cfg.DiscoveryPort}); err != nil {
		return
	}
	var buf [2048]byte
	for ctx.Err() == nil && time.Now().Before(deadline) {
		n, addr, err := conn.ReadFromUDP(buf[:])
		if err != nil {
			return
		}
		var answer struct {
			Service     string
			V, Port     int
			TLS         bool
			Fingerprint string
		}
		if json.Unmarshal(buf[:n], &answer) != nil || answer.Service != "desk-ping" || answer.V != 1 ||
			!answer.TLS || normalizePin(answer.Fingerprint) != c.cfg.Fingerprint {
			continue
		}
		verify, cancel := context.WithDeadline(ctx, deadline)
		applied := c.switchEndpoint(verify, addr.IP.String(), answer.Port)
		cancel()
		if applied {
			return
		}
	}
}

func configError(err error) string {
	return fmt.Sprintf("配置加载失败：%s", err)
}
