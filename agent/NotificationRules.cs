using System;
using System.Collections.Generic;

namespace DeskPing
{
    public static class NotificationRules
    {
        public static string ReportUrl(string value)
        {
            if (!Uri.TryCreate(value, UriKind.Absolute, out Uri uri) ||
                (uri.Scheme != Uri.UriSchemeHttps && uri.Scheme != Uri.UriSchemeHttp) ||
                string.IsNullOrEmpty(uri.Host) || !string.IsNullOrEmpty(uri.UserInfo))
                return null;
            return uri.AbsoluteUri;
        }

        public static bool ValidAddress(string host, int port) =>
            port > 0 && port <= 65535 && Uri.CheckHostName(host) != UriHostNameType.Unknown;

        public static bool Sticky(string level, string priority) =>
            level == "error" || priority == "critical" || priority == "high";
    }

    // 待显示的消息保留最新连接的确认回调；显示过的消息只需重新确认。
    public sealed class DisplayTracker
    {
        private readonly Dictionary<string, Action> _pending = new Dictionary<string, Action>();
        private readonly HashSet<string> _seen = new HashSet<string>();
        private readonly Queue<string> _order = new Queue<string>();

        public bool Enqueue(string id, Action acknowledge)
        {
            if (string.IsNullOrEmpty(id)) return true;
            if (_seen.Contains(id))
            {
                acknowledge?.Invoke();
                return false;
            }
            bool first = !_pending.ContainsKey(id);
            _pending[id] = acknowledge;
            return first;
        }

        public void Displayed(string id)
        {
            if (string.IsNullOrEmpty(id) || !_pending.TryGetValue(id, out Action acknowledge)) return;
            _pending.Remove(id);
            _seen.Add(id);
            _order.Enqueue(id);
            if (_order.Count > 500) _seen.Remove(_order.Dequeue());
            acknowledge?.Invoke();
        }
    }
}
