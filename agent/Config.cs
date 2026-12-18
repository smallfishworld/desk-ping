using System;
using System.Collections.Generic;
using System.IO;
using System.Reflection;
using System.Security.Cryptography;
using System.Text;

namespace DeskPing
{
    public class AgentConfig
    {
        public const string BundleResource = "DeskPing.GatewayDefaults.json";
        public string Host = "";
        public int Port = 8443;
        public bool UseTls = true;
        public string Fingerprint = "";
        public int DurationSec = 8;
        public bool Sound = false;
        public int DiscoveryPort = 49321;
        public bool AllowManagedNotifications = false;

        private string _policyDirectory;
        private volatile NotificationPreferences _managed;
        public NotificationPreferences EffectiveNotifications =>
            _managed ?? new NotificationPreferences(DurationSec, Sound);

        public static string ConfigPath =>
            Path.Combine(Path.GetDirectoryName(Assembly.GetExecutingAssembly().Location) ?? ".", "config.json");

        public static AgentConfig Load()
        {
            string embedded = null, local = null;
            using (var resource = Assembly.GetExecutingAssembly().GetManifestResourceStream(BundleResource))
            {
                if (resource != null)
                    using (var reader = new StreamReader(resource)) embedded = reader.ReadToEnd();
            }
            try { if (File.Exists(ConfigPath)) local = File.ReadAllText(ConfigPath); }
            catch (IOException) { }
            catch (UnauthorizedAccessException) { }
            string userData = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            return FromSources(embedded, local, string.IsNullOrEmpty(userData) ? null :
                Path.Combine(userData, "DeskPing", "notification-policy"));
        }

        internal static AgentConfig FromSources(string embedded, string local, string policyDirectory)
        {
            var cfg = new AgentConfig { _policyDirectory = policyDirectory };
            var defaults = Json.ParseObject(embedded);
            bool bundled = cfg.ReadConnection(defaults, true);
            if (bundled) cfg.ReadPreferences(defaults);

            var overrides = Json.ParseObject(local);
            cfg.ReadConnection(overrides, bundled);
            cfg.ReadPreferences(overrides);
            cfg.ReloadManagedNotifications();
            return cfg;
        }

        private bool ReadConnection(Dictionary<string, object> values, bool requirePin)
        {
            if (!values.ContainsKey("host")) return false;
            string host = Json.GetString(values, "host", "").Trim();
            int port = 8443;
            int discoveryPort = 49321;
            if (values.ContainsKey("port") && !Range(values, "port", 1, 65535, out port)) return false;
            if (values.ContainsKey("discoveryPort") && !Range(values, "discoveryPort", 0, 65535, out discoveryPort)) return false;
            if (!NotificationRules.ValidAddress(host, port)) return false;
            if (values.TryGetValue("useTls", out object rawTls) && !(rawTls is bool)) return false;
            bool tls = !false.Equals(rawTls);
            if (values.TryGetValue("fingerprint", out object rawPin) && !(rawPin is string)) return false;
            string pin = NormalizeFingerprint(rawPin as string);
            if ((pin.Length != 0 && !IsFingerprint(pin)) || (requirePin && (!tls || !IsFingerprint(pin)))) return false;
            Host = host;
            Port = port;
            UseTls = tls;
            Fingerprint = pin;
            DiscoveryPort = discoveryPort;
            return true;
        }

        private void ReadPreferences(Dictionary<string, object> values)
        {
            if (Range(values, "durationSec", 3, 60, out int duration)) DurationSec = duration;
            if (values.TryGetValue("sound", out object sound) && sound is bool b) Sound = b;
            if (values.TryGetValue("allowManagedNotifications", out object manage) && manage is bool m)
                AllowManagedNotifications = m;
        }

        internal static bool Range(Dictionary<string, object> values, string key, int min, int max, out int number)
        {
            double value = Json.GetNumber(values, key, -1);
            number = (int)value;
            return value >= min && value <= max && value == number;
        }

        internal static string NormalizeFingerprint(string value) =>
            (value ?? "").Replace(":", "").Replace("-", "").Replace(" ", "").ToUpperInvariant();

        private static bool IsFingerprint(string value)
        {
            if (value.Length != 64) return false;
            foreach (char c in value)
                if (!((c >= '0' && c <= '9') || (c >= 'A' && c <= 'F'))) return false;
            return true;
        }

        public bool CanManageNotifications =>
            IsConfigured && UseTls && AllowManagedNotifications && IsFingerprint(Fingerprint);

        // 单一固定位置，按网关地址与已固定证书隔离各部署偏好。
        private string PolicyPath()
        {
            using (var sha = SHA256.Create())
            {
                var id = new UriBuilder("wss", Host, Port, "/ws").Uri.AbsoluteUri + "|" + Fingerprint;
                string hash = BitConverter.ToString(sha.ComputeHash(Encoding.UTF8.GetBytes(id))).Replace("-", "");
                return Path.Combine(_policyDirectory, hash + ".json");
            }
        }

        internal void ReloadManagedNotifications()
        {
            _managed = null;
            if (!CanManageNotifications || string.IsNullOrEmpty(_policyDirectory)) return;
            try
            {
                string file = PolicyPath();
                if (File.Exists(file) && NotificationPreferences.TryParse(
                    Json.ParseObject(File.ReadAllText(file)), out var preferences))
                    _managed = preferences;
            }
            catch (IOException) { }
            catch (UnauthorizedAccessException) { }
        }

        internal bool TryApplyManagedNotifications(NotificationPreferences preferences)
        {
            if (!CanManageNotifications || string.IsNullOrEmpty(_policyDirectory)) return false;
            string temp = null;
            try
            {
                string file = PolicyPath();
                if (preferences == null)
                {
                    if (File.Exists(file)) File.Delete(file);
                }
                else
                {
                    if (_managed != null && _managed.DurationSec == preferences.DurationSec &&
                        _managed.Sound == preferences.Sound && File.Exists(file)) return true;
                    Directory.CreateDirectory(_policyDirectory);
                    temp = file + "." + Guid.NewGuid().ToString("N");
                    File.WriteAllText(temp, preferences.ToJson());
                    if (File.Exists(file)) File.Replace(temp, file, null);
                    else File.Move(temp, file);
                    temp = null;
                }
                _managed = preferences;
                return true;
            }
            catch (IOException) { return false; }
            catch (UnauthorizedAccessException) { return false; }
            finally
            {
                if (temp != null)
                    try { File.Delete(temp); } catch (IOException) { } catch (UnauthorizedAccessException) { }
            }
        }

        public void Save()
        {
            string json = "{\n" +
                $"  \"host\": \"{Json.Escape(Host)}\",\n" +
                $"  \"port\": {Port},\n" +
                $"  \"useTls\": {(UseTls ? "true" : "false")},\n" +
                $"  \"fingerprint\": \"{Json.Escape(Fingerprint)}\",\n" +
                $"  \"durationSec\": {DurationSec},\n" +
                $"  \"sound\": {(Sound ? "true" : "false")},\n" +
                $"  \"allowManagedNotifications\": {(AllowManagedNotifications ? "true" : "false")},\n" +
                $"  \"discoveryPort\": {DiscoveryPort}\n" +
                "}\n";
            File.WriteAllText(ConfigPath, json);
        }

        public bool IsConfigured => !string.IsNullOrWhiteSpace(Host);
    }

    public sealed class NotificationPreferences
    {
        public int DurationSec { get; }
        public bool Sound { get; }

        internal NotificationPreferences(int durationSec, bool sound)
        {
            DurationSec = durationSec;
            Sound = sound;
        }

        internal string ToJson() =>
            $"{{\"durationSec\":{DurationSec},\"sound\":{(Sound ? "true" : "false")}}}";

        internal static bool TryParse(Dictionary<string, object> values, out NotificationPreferences preferences)
        {
            preferences = null;
            if (values.Count != 2 || !AgentConfig.Range(values, "durationSec", 3, 60, out int duration) ||
                !values.TryGetValue("sound", out object raw) || !(raw is bool sound)) return false;
            preferences = new NotificationPreferences(duration, sound);
            return true;
        }

        internal static bool TryParseMessage(Dictionary<string, object> values, out int revision, out NotificationPreferences preferences)
        {
            revision = 0;
            preferences = null;
            if (values.Count != 5 || !AgentConfig.Range(values, "revision", 1, int.MaxValue, out revision) ||
                !values.TryGetValue("durationSec", out object duration) ||
                !values.TryGetValue("sound", out object sound)) return false;
            if (duration == null && sound == null) return true;
            return TryParse(new Dictionary<string, object> { ["durationSec"] = duration, ["sound"] = sound },
                out preferences);
        }
    }
}
