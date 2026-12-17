using System;
using System.Collections.Generic;
using System.Net;
using System.Net.Security;
using System.Net.Sockets;
using System.Net.WebSockets;
using System.Security.Cryptography;
using System.Security.Cryptography.X509Certificates;
using System.Text;
using System.Threading;
using System.Threading.Tasks;

namespace DeskPing
{
    public class Notification
    {
        public string Id;
        public string App;
        public string Title;
        public string Body;
        public string Url;
        public string Level = "info";
        public string Priority = "normal";
        public DateTime ReceivedAt = DateTime.Now;
    }

    public enum ConnState { Disconnected, Connecting, Connected, CertError, NotConfigured }

    /// <summary>与网关的 WebSocket 连接：注册、心跳、重连退避、迁移指令、广播探测兜底、证书指纹固定。</summary>
    public class GatewayClient
    {
        private readonly AgentConfig _cfg;
        private readonly string _username;
        private CancellationTokenSource _cts;
        private ClientWebSocket _ws;
        private int _failCount;
        private bool _certError;

        public event Action<Notification> OnNotify;
        public event Action<ConnState> OnStateChanged;
        public ConnState State { get; private set; } = ConnState.Disconnected;

        public GatewayClient(AgentConfig cfg)
        {
            _cfg = cfg;
            _username = Environment.UserName;
            ServicePointManager.SecurityProtocol = SecurityProtocolType.Tls12;
            ServicePointManager.ServerCertificateValidationCallback = ValidateCertificate;
        }

        private bool ValidateCertificate(object sender, X509Certificate cert, X509Chain chain, SslPolicyErrors errors)
        {
            if (cert == null) return false;
            if (string.IsNullOrWhiteSpace(_cfg.Fingerprint))
            {
                // 未配置指纹时退回系统校验（内网 CA 场景）
                return errors == SslPolicyErrors.None;
            }
            using (var sha = SHA256.Create())
            {
                byte[] hash = sha.ComputeHash(cert.GetRawCertData());
                string fp = BitConverter.ToString(hash).Replace("-", "");
                bool ok = string.Equals(fp, _cfg.Fingerprint.Replace(":", "").Replace(" ", ""), StringComparison.OrdinalIgnoreCase);
                if (!ok) _certError = true;
                return ok;
            }
        }

        public void Start()
        {
            _cts = new CancellationTokenSource();
            Task.Run(() => RunLoop(_cts.Token));
        }

        public void Stop()
        {
            _cts?.Cancel();
            try { _ws?.Abort(); } catch { }
        }

        private void SetState(ConnState s)
        {
            State = s;
            OnStateChanged?.Invoke(s);
        }

        private async Task RunLoop(CancellationToken ct)
        {
            int backoffSec = 1;
            while (!ct.IsCancellationRequested)
            {
                if (!_cfg.IsConfigured)
                {
                    SetState(ConnState.NotConfigured);
                    await Task.Delay(5000, ct).ConfigureAwait(false);
                    continue;
                }
                try
                {
                    SetState(ConnState.Connecting);
                    _certError = false;
                    await ConnectAndServe(ct).ConfigureAwait(false);
                    backoffSec = 1;
                    _failCount = 0;
                }
                catch (OperationCanceledException) { break; }
                catch
                {
                    _failCount++;
                    SetState(_certError ? ConnState.CertError : ConnState.Disconnected);
                    // 连续失败 5 次后广播探测兜底（服务器换地址场景）
                    if (_failCount >= 5)
                    {
                        await TryDiscovery(ct).ConfigureAwait(false);
                        _failCount = 0;
                    }
                }
                if (ct.IsCancellationRequested) break;
                await Task.Delay(TimeSpan.FromSeconds(backoffSec), ct).ConfigureAwait(false);
                backoffSec = Math.Min(backoffSec * 2, 60);
            }
        }

        private async Task ConnectAndServe(CancellationToken ct)
        {
            _ws = new ClientWebSocket();
            string scheme = _cfg.UseTls ? "wss" : "ws";
            var uri = new Uri($"{scheme}://{_cfg.Host}:{_cfg.Port}/ws");
            using (var connectCts = CancellationTokenSource.CreateLinkedTokenSource(ct))
            {
                connectCts.CancelAfter(TimeSpan.FromSeconds(10));
                await _ws.ConnectAsync(uri, connectCts.Token).ConfigureAwait(false);
            }

            string register = "{\"type\":\"register\",\"v\":1" +
                $",\"username\":\"{Json.Escape(_username)}\"" +
                $",\"machine\":\"{Json.Escape(Environment.MachineName)}\"" +
                ",\"platform\":\"windows\",\"agentVersion\":\"0.1.0\"}";
            await SendText(register, ct).ConfigureAwait(false);

            var buffer = new byte[65536];
            var sb = new StringBuilder();
            while (_ws.State == WebSocketState.Open && !ct.IsCancellationRequested)
            {
                WebSocketReceiveResult result;
                using (var recvCts = CancellationTokenSource.CreateLinkedTokenSource(ct))
                {
                    recvCts.CancelAfter(TimeSpan.FromSeconds(90)); // 心跳 30s，90s 无消息判定失效
                    result = await _ws.ReceiveAsync(new ArraySegment<byte>(buffer), recvCts.Token).ConfigureAwait(false);
                }
                if (result.MessageType == WebSocketMessageType.Close) break;
                sb.Append(Encoding.UTF8.GetString(buffer, 0, result.Count));
                if (!result.EndOfMessage) continue;
                string text = sb.ToString();
                sb.Clear();
                await HandleMessage(text, ct).ConfigureAwait(false);
            }
            throw new InvalidOperationException("connection closed");
        }

        private async Task HandleMessage(string text, CancellationToken ct)
        {
            var obj = Json.ParseObject(text);
            string type = Json.GetString(obj, "type");
            switch (type)
            {
                case "registered":
                    SetState(ConnState.Connected);
                    break;
                case "ping":
                    await SendText("{\"type\":\"pong\",\"v\":1}", ct).ConfigureAwait(false);
                    break;
                case "notify":
                {
                    var n = new Notification
                    {
                        Id = Json.GetString(obj, "id"),
                        App = Json.GetString(obj, "app"),
                        Title = Json.GetString(obj, "title", ""),
                        Body = Json.GetString(obj, "body", ""),
                        Url = Json.GetString(obj, "url"),
                        Level = Json.GetString(obj, "level", "info"),
                        Priority = Json.GetString(obj, "priority", "normal"),
                    };
                    OnNotify?.Invoke(n);
                    if (!string.IsNullOrEmpty(n.Id))
                        await SendText($"{{\"type\":\"ack\",\"v\":1,\"id\":\"{Json.Escape(n.Id)}\"}}", ct).ConfigureAwait(false);
                    break;
                }
                case "migrate":
                {
                    string host = Json.GetString(obj, "host");
                    int port = (int)Json.GetNumber(obj, "port", _cfg.Port);
                    if (!string.IsNullOrWhiteSpace(host))
                    {
                        _cfg.Host = host;
                        _cfg.Port = port;
                        try { _cfg.Save(); } catch { }
                        // 断开当前连接，RunLoop 会按新地址重连
                        try { _ws?.Abort(); } catch { }
                    }
                    break;
                }
                // notice 及未知类型：忽略（协议向前兼容）
            }
        }

        private async Task SendText(string text, CancellationToken ct)
        {
            byte[] bytes = Encoding.UTF8.GetBytes(text);
            await _ws.SendAsync(new ArraySegment<byte>(bytes), WebSocketMessageType.Text, true, ct).ConfigureAwait(false);
        }

        /// <summary>局域网广播探测：找到网关后须指纹一致才采纳新地址。</summary>
        private async Task TryDiscovery(CancellationToken ct)
        {
            try
            {
                using (var udp = new UdpClient())
                {
                    udp.EnableBroadcast = true;
                    byte[] probe = Encoding.UTF8.GetBytes("DESKPING_DISCOVER v1");
                    await udp.SendAsync(probe, probe.Length, new IPEndPoint(IPAddress.Broadcast, _cfg.DiscoveryPort)).ConfigureAwait(false);
                    var recvTask = udp.ReceiveAsync();
                    var done = await Task.WhenAny(recvTask, Task.Delay(2000, ct)).ConfigureAwait(false);
                    if (done != recvTask) return;
                    var result = await recvTask.ConfigureAwait(false);
                    var obj = Json.ParseObject(Encoding.UTF8.GetString(result.Buffer));
                    if (Json.GetString(obj, "service") != "desk-ping") return;
                    string fp = Json.GetString(obj, "fingerprint", "");
                    if (!string.IsNullOrWhiteSpace(_cfg.Fingerprint) &&
                        !string.Equals(fp, _cfg.Fingerprint.Replace(":", "").Replace(" ", ""), StringComparison.OrdinalIgnoreCase))
                    {
                        return; // 指纹不符，疑似冒充，拒绝采纳
                    }
                    _cfg.Host = result.RemoteEndPoint.Address.ToString();
                    _cfg.Port = (int)Json.GetNumber(obj, "port", _cfg.Port);
                    try { _cfg.Save(); } catch { }
                }
            }
            catch
            {
                // 探测失败静默，继续按原配置重试
            }
        }
    }
}
