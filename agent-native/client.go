package main

import (
	"context"
	"deskping/nativeagent/internal/provision"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"runtime"
	"sort"
	"time"

	"github.com/coder/websocket"
)

var agentVersion = "dev"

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
	Displayed func() `json:"-"`
}

func (n notice) sticky() bool {
	return n.Level == "error" || n.Priority == "high" || n.Priority == "critical"
}

// Keep important cards visible until there is demand for their slot.
func yieldCard(active []notice, waiting int, now time.Time) int {
	if waiting == 0 || len(active) < 3 {
		return -1
	}
	for _, n := range active {
		if !n.sticky() {
			return -1
		}
	}
	for i, n := range active {
		if now.Sub(n.Received) >= 30*time.Second {
			return i
		}
	}
	return -1
}

func (n notice) expired() bool { return n.ExpiresAt > 0 && time.Now().UnixMilli() >= n.ExpiresAt }

type clientPolicy struct {
	Rev          int64 `json:"rev"`
	DurationSec  int   `json:"durationSec"`
	Sound        bool  `json:"sound"`
	SystemNotify bool  `json:"systemNotify"`
	HistoryDays  int   `json:"historyDays"`
	Force        bool  `json:"force"`
}

func (p clientPolicy) valid() bool {
	return p.Rev >= 0 && p.DurationSec >= 3 && p.DurationSec <= 60 && p.HistoryDays >= minHistoryDays && p.HistoryDays <= maxHistoryDays
}

type hooks struct {
	status  func(string)
	notify  func(notice)
	policy  func(clientPolicy)
	restart func()
}

type client struct {
	cfg            config
	user           string
	machine        string
	ui             hooks
	routeStatePath string // Empty in shipped EXEs; unit tests isolate the application journal.
	arch           string
	version        string
	binarySHA256   string
	exePath        string
	noAutostart    bool
	applyUpgradeFn func(patched []byte) (string, error)
	lookupIP       func(context.Context, string, string) ([]netip.Addr, error)
	dnsCursor      int
}

func (c *client) effectiveArch() string {
	if c.arch != "" {
		return c.arch
	}
	return runtime.GOARCH
}

func (c *client) effectiveVersion() string {
	if c.version != "" {
		return c.version
	}
	return agentVersion
}

func (c *client) effectiveBinarySHA256() string {
	if c.binarySHA256 != "" {
		return c.binarySHA256
	}
	if c.exePath != "" {
		c.binarySHA256 = templateBinarySHA256(c.exePath, offlineSlot)
	}
	return c.binarySHA256
}

func (c *client) run(ctx context.Context) {
	if !c.cfg.valid() {
		c.ui.status("未配置有效的网关地址")
		return
	}
	routes, err := loadTrustedRoutes(c.cfg.TrustCode, c.routeStatePath, c.user, c.machine)
	if err != nil {
		c.ui.status("无法使用已保存的网关路由：" + err.Error())
		return
	}
	delay := time.Second
	var active *registeredConn
	defer func() {
		if active != nil {
			_ = active.conn.CloseNow()
		}
	}()
	for ctx.Err() == nil {
		if active == nil {
			active, err = c.connectBootstrap(ctx, routes)
		}
		started := time.Now()
		if active != nil {
			active, err = c.serveConnection(ctx, active, routes)
			if errors.Is(err, errUpgradeRestart) {
				return
			}
			if active != nil {
				delay = time.Second
				continue
			}
		}
		if ctx.Err() != nil {
			return
		}
		if time.Since(started) > 15*time.Second {
			delay = time.Second
		}
		switch {
		case routes != nil && routes.latest.Sequence > 0:
			c.ui.status("已保存的网关 " + routes.latest.Host + " 暂不可用，正在重试（不退回旧址）")
		case routes != nil:
			c.ui.status("未连接到受信网关，正在重试")
		default:
			c.ui.status("连接断开，正在重试")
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
	conn, _, err := websocket.Dial(timeout, cfg.wsURL(), &websocket.DialOptions{HTTPClient: httpClient()})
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

type registeredConn struct {
	conn         *websocket.Conn
	cfg          config
	heartbeatSec int
	policy       *clientPolicy
}

func (c *client) connectBootstrap(ctx context.Context, routes *trustedRoutes) (*registeredConn, error) {
	if routes != nil && routes.latest.Sequence > 0 {
		c.ui.status("正在连接已保存的受信网关 " + routes.latest.Host)
		return c.openSession(ctx, routes.latest.config(c.cfg), routes, &routes.latest)
	}
	attempted := make(map[routeEndpoint]bool)
	if c.cfg.Host != "" {
		c.ui.status("正在验证网关 " + c.cfg.Host)
		resolving, stop := context.WithTimeout(ctx, 3*time.Second)
		lookup := c.lookupIP
		if lookup == nil {
			lookup = net.DefaultResolver.LookupNetIP
		}
		ipList, _ := lookup(resolving, "ip4", c.cfg.Host)
		stop()
		choices := dnsEndpoints(ipList, c.cfg.Port, routes != nil)
		for _, endpoint := range rotateEndpoints(choices, &c.dnsCursor) {
			if ctx.Err() != nil {
				break
			}
			attempted[endpoint] = true
			if active, err := c.openSession(ctx, endpoint.config(c.cfg), routes, nil); err == nil {
				return active, nil
			}
		}
	}
	if routes != nil && routes.discoveryPort != 0 {
		c.ui.status("正在查找同网段的受信网关")
		discoveryCtx, stop := context.WithCancel(ctx)
		defer stop()
		probes := 0
		for endpoint := range routes.discover(discoveryCtx) {
			if attempted[endpoint] || ctx.Err() != nil {
				continue
			}
			attempted[endpoint] = true
			if active, err := c.openSession(ctx, endpoint.config(c.cfg), routes, nil); err == nil {
				return active, nil
			}
			probes++
			if probes >= 3 {
				break
			}
		}
	}
	return nil, errors.New("未找到可用网关")
}

func dnsEndpoints(ips []netip.Addr, port int, trusted bool) []routeEndpoint {
	var result []routeEndpoint
	seen := map[string]bool{}
	for _, ip := range ips {
		ip = ip.Unmap()
		address := ip.String()
		if seen[address] || !ip.Is4() || !provision.PrivateIPv4(net.IP(ip.AsSlice())) || trusted && ip.IsLoopback() {
			continue
		}
		seen[address] = true
		result = append(result, routeEndpoint{address, port})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Host < result[j].Host })
	return result
}

// Bound each attempt but rotate the starting address across reconnects.
func rotateEndpoints(choices []routeEndpoint, cursor *int) []routeEndpoint {
	if len(choices) == 0 {
		return nil
	}
	start := *cursor % len(choices)
	count := min(3, len(choices))
	result := make([]routeEndpoint, count)
	for i := range result {
		result[i] = choices[(start+i)%len(choices)]
	}
	*cursor = (start + count) % len(choices)
	return result
}

func (c *client) openSession(ctx context.Context, cfg config, routes *trustedRoutes, plan *routeMigration) (*registeredConn, error) {
	budget := 12 * time.Second
	if routes != nil {
		budget = 5 * time.Second
	}
	verifyCtx, finish := context.WithTimeout(ctx, budget)
	defer finish()
	conn, err := dial(verifyCtx, cfg)
	if err != nil {
		return nil, err
	}
	success := false
	defer func() {
		if !success {
			_ = conn.CloseNow()
		}
	}()

	if routes != nil {
		if err := verifyRouteSocket(verifyCtx, conn, routes.key, routeEndpoint{cfg.Host, cfg.Port}, plan); err != nil {
			return nil, err
		}
	}
	reg := map[string]any{
		"type":         "register",
		"username":     c.user,
		"machine":      c.machine,
		"platform":     "windows",
		"arch":         c.effectiveArch(),
		"agentVersion": c.effectiveVersion(),
	}
	if binSHA := c.effectiveBinarySHA256(); binSHA != "" {
		reg["binarySha256"] = binSHA
	}
	if err := writeFrame(verifyCtx, conn, reg); err != nil {
		return nil, err
	}
	kind, data, err := conn.Read(verifyCtx)
	if err != nil {
		return nil, err
	}
	var registration struct {
		Type            string
		V, HeartbeatSec int
		ClientPolicy    *clientPolicy `json:"clientPolicy"`
	}
	if kind != websocket.MessageText || json.Unmarshal(data, &registration) != nil || registration.Type != "registered" ||
		registration.V != 1 || registration.HeartbeatSec < 1 || registration.HeartbeatSec > 86400 {
		return nil, errors.New("invalid gateway registration")
	}
	success = true
	return &registeredConn{conn: conn, cfg: cfg, heartbeatSec: registration.HeartbeatSec, policy: registration.ClientPolicy}, nil
}

// Run a conventional single session; compatibility tests exercise the existing
// manually configured client using the same connection and notification path.
func (c *client) session(ctx context.Context) error {
	active, err := c.openSession(ctx, c.cfg, nil, nil)
	if err != nil {
		return err
	}
	_, err = c.serveConnection(ctx, active, nil)
	return err
}

type routeCandidate struct {
	active *registeredConn
	err    error
}

type upgradeOutcome struct {
	sequence int64
	version  string
	status   string
}

func (c *client) verifyCandidate(ctx context.Context, base config, routes *trustedRoutes, plan routeMigration) <-chan routeCandidate {
	ready := make(chan routeCandidate)
	go func() {
		sent := false
		defer func() {
			if r := recover(); r != nil {
				logPanic("client.verifyCandidate", r)
				if !sent {
					select {
					case ready <- routeCandidate{err: errors.New("candidate panic")}:
					case <-ctx.Done():
					}
				}
			}
		}()
		active, err := c.openSession(ctx, plan.config(base), routes, &plan)
		sent = true
		select {
		case ready <- routeCandidate{active, err}:
		case <-ctx.Done():
			if active != nil {
				_ = active.conn.CloseNow()
			}
		}
	}()
	return ready
}

func (c *client) serveConnection(root context.Context, s *registeredConn, routes *trustedRoutes) (*registeredConn, error) {
	conn := s.conn
	defer conn.CloseNow()
	ctx, cancel := context.WithCancel(root)
	defer cancel()
	c.ui.status("已连接 " + s.cfg.Host + ":" + fmt.Sprint(s.cfg.Port))
	if s.policy != nil && s.policy.valid() && c.ui.policy != nil {
		c.ui.policy(*s.policy)
	}
	type frame struct {
		data []byte
		err  error
	}
	incoming := make(chan frame, 1)
	var source <-chan frame = incoming
	acks := make(chan string, 128)
	readTimeout := time.Duration(s.heartbeatSec) * 2500 * time.Millisecond
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logPanic("client.wsRead", r)
				select {
				case incoming <- frame{err: errors.New("ws reader panic")}:
				case <-ctx.Done():
				}
			}
		}()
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
	var candidate <-chan routeCandidate
	var stopCandidate context.CancelFunc
	defer func() {
		if stopCandidate != nil {
			stopCandidate()
		}
	}()
	var upgradeDone <-chan upgradeOutcome
	var stopUpgrade context.CancelFunc
	defer func() {
		if stopUpgrade != nil {
			stopUpgrade()
		}
	}()
	var plan routeMigration
	var lastAttempt int64
	var lastAttemptAt time.Time
	var lastUpgradeSeq int64
	var lastUpgradeAt time.Time
	var sourceError error
	result := func(sequence int64, status string) {
		if source == nil {
			return
		}
		deadline, finish := context.WithTimeout(ctx, 750*time.Millisecond)
		defer finish()
		_ = writeFrame(deadline, conn, map[string]any{"type": "routing_result", "sequence": sequence, "status": status})
	}
	upgradeReport := func(sequence int64, version, status string) {
		if source == nil {
			return
		}
		deadline, finish := context.WithTimeout(ctx, 1500*time.Millisecond)
		defer finish()
		_ = writeFrame(deadline, conn, map[string]any{
			"type": "upgrade_result", "sequence": sequence, "version": version, "status": status,
		})
	}
	for {
		if source == nil && candidate == nil && upgradeDone == nil {
			return nil, sourceError
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case id := <-acks:
			if source != nil {
				writeCtx, done := context.WithTimeout(ctx, 5*time.Second)
				err := writeFrame(writeCtx, conn, map[string]any{"type": "ack", "id": id})
				done()
				if err != nil {
					source, sourceError = nil, err
				}
			}
		case upOut := <-upgradeDone:
			stopUpgrade()
			stopUpgrade, upgradeDone = nil, nil
			upgradeReport(upOut.sequence, upOut.version, upOut.status)
			if upOut.status == "staged" || upOut.status == "applied" {
				c.ui.status("客户端更新 " + upOut.version + " 已交接，正在重启")
				if c.ui.restart != nil {
					c.ui.restart()
				}
				return nil, errUpgradeRestart
			}
			if source != nil {
				c.ui.status("已连接 " + s.cfg.Host + ":" + fmt.Sprint(s.cfg.Port))
			}
		case outcome := <-candidate:
			stopCandidate()
			stopCandidate, candidate = nil, nil
			if outcome.err != nil {
				result(plan.Sequence, "unavailable")
				c.ui.status("目标网关不可用或身份不匹配，原网关地址未变")
				continue
			}
			if !routeFresh(plan.IssuedAt, plan.ExpiresAt, time.Now()) {
				outcome.active.conn.CloseNow()
				result(plan.Sequence, "expired")
				continue
			}
			if err := routes.persist(plan); err != nil {
				outcome.active.conn.CloseNow()
				result(plan.Sequence, "save_failed")
				c.ui.status("无法保存新网关，原网关地址未变")
				continue
			}
			result(plan.Sequence, "applied")
			return outcome.active, nil
		case wire := <-source:
			if wire.err != nil {
				source, sourceError = nil, wire.err
				continue
			}
			var msg struct {
				notice
				V    int
				Type string
			}
			if json.Unmarshal(wire.data, &msg) != nil || msg.V != 1 {
				source, sourceError = nil, errors.New("invalid DeskPing frame")
				continue
			}
			switch msg.Type {
			case "ping":
				writeCtx, done := context.WithTimeout(ctx, 5*time.Second)
				err := writeFrame(writeCtx, conn, map[string]any{"type": "pong"})
				done()
				if err != nil {
					source, sourceError = nil, err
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
						cancel() // Let redelivery recover without blocking the UI thread.
					}
				}
				c.ui.notify(n)
			case "client_policy":
				var p clientPolicy
				if json.Unmarshal(wire.data, &p) == nil && p.valid() && c.ui.policy != nil {
					c.ui.policy(p)
				}
			case "routing_migration":
				if routes == nil || len(wire.data) > routeFrameLimit {
					continue
				}
				var next routeMigration
				if strictJSON(wire.data, &next) != nil || !next.authentic(routes.key) || !next.forAgent(c.user, c.machine) {
					continue
				}
				if next.Sequence <= routes.latest.Sequence {
					if next.Sequence == routes.latest.Sequence && next.Sig == routes.latest.Sig {
						result(next.Sequence, "already_applied")
					}
					continue
				}
				now := time.Now()
				if !routeFresh(next.IssuedAt, next.ExpiresAt, now) {
					result(next.Sequence, "expired")
					continue
				}
				if next.Sequence < lastAttempt || (next.Sequence == lastAttempt &&
					(candidate != nil || now.Sub(lastAttemptAt) < 10*time.Second)) {
					continue
				}
				if stopCandidate != nil {
					stopCandidate()
				}
				lastAttempt, lastAttemptAt = next.Sequence, now
				plan = next
				c.ui.status("正在验证新网关 " + next.Host + "，旧连接继续接收")
				check, stop := context.WithCancel(ctx)
				stopCandidate = stop
				candidate = c.verifyCandidate(check, s.cfg, routes, plan)
			case "client_upgrade":
				if routes == nil || len(wire.data) > routeFrameLimit {
					continue
				}
				var up clientUpgrade
				if strictJSON(wire.data, &up) != nil || !up.authentic(routes.key) || !up.forAgent(c.user, c.machine, c.effectiveArch()) {
					continue
				}
				verCmp := compareUpgradeVersions(up.Version, c.effectiveVersion())
				if verCmp < 0 {
					upgradeReport(up.Sequence, up.Version, "downgrade_blocked")
					continue
				}
				if verCmp == 0 {
					if curSHA := c.effectiveBinarySHA256(); curSHA == "" || curSHA == up.SHA256 {
						upgradeReport(up.Sequence, up.Version, "already_current")
						continue
					}
				}
				now := time.Now()
				if !routeFresh(up.IssuedAt, up.ExpiresAt, now) {
					upgradeReport(up.Sequence, up.Version, "expired")
					continue
				}
				if upgradeDone != nil || up.Sequence < lastUpgradeSeq || (up.Sequence == lastUpgradeSeq && now.Sub(lastUpgradeAt) < 60*time.Second) {
					continue
				}
				lastUpgradeSeq, lastUpgradeAt = up.Sequence, now
				upCtx, stop := context.WithCancel(ctx)
				stopUpgrade = stop
				ch := make(chan upgradeOutcome, 1)
				upgradeDone = ch
				c.ui.status("正在静默下载客户端更新 " + up.Version)
				go func(target clientUpgrade, arch string) {
					sent := false
					defer func() {
						if r := recover(); r != nil {
							logPanic("client.upgrade", r)
							if !sent {
								ch <- upgradeOutcome{sequence: target.Sequence, version: target.Version, status: "replace_failed"}
							}
						}
					}()
					raw, dlErrStatus := downloadUpgrade(upCtx, s.cfg, target.SHA256, target.Size)
					if dlErrStatus != "" {
						sent = true
						ch <- upgradeOutcome{sequence: target.Sequence, version: target.Version, status: dlErrStatus}
						return
					}
					patched, slotErrStatus, err := transplantConfigSlot(raw, offlineSlot, bundleDefaults, arch)
					if err != nil {
						sent = true
						ch <- upgradeOutcome{sequence: target.Sequence, version: target.Version, status: slotErrStatus}
						return
					}
					if upCtx.Err() != nil {
						return
					}
					apply := c.applyUpgradeFn
					if apply == nil {
						apply = func(data []byte) (string, error) {
							return stageAndLaunchUpgrade(c.exePath, raw, target, c.noAutostart)
						}
					}
					status, applyErr := apply(patched)
					if applyErr != nil {
						writeCrashLog("client.upgrade.apply", applyErr, nil)
					}
					sent = true
					ch <- upgradeOutcome{sequence: target.Sequence, version: target.Version, status: status}
				}(up, c.effectiveArch())
			}
		}
	}
}

func configError(err error) string { return fmt.Sprintf("配置加载失败：%s", err) }
