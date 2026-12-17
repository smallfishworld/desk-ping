using System;
using System.IO;
using System.Reflection;

namespace DeskPing
{
    public class AgentConfig
    {
        public string Host = "";
        public int Port = 8443;
        public bool UseTls = true;
        public string Fingerprint = "";
        public int DurationSec = 8;
        public bool Sound = false;
        public int DiscoveryPort = 49321;

        public static string ConfigPath =>
            Path.Combine(Path.GetDirectoryName(Assembly.GetExecutingAssembly().Location) ?? ".", "config.json");

        public static AgentConfig Load()
        {
            var cfg = new AgentConfig();
            try
            {
                if (File.Exists(ConfigPath))
                {
                    var obj = Json.ParseObject(File.ReadAllText(ConfigPath));
                    cfg.Host = Json.GetString(obj, "host", cfg.Host);
                    cfg.Port = (int)Json.GetNumber(obj, "port", cfg.Port);
                    cfg.UseTls = !(obj.TryGetValue("useTls", out object t) && t is bool b && !b);
                    cfg.Fingerprint = Json.GetString(obj, "fingerprint", cfg.Fingerprint);
                    cfg.DurationSec = (int)Json.GetNumber(obj, "durationSec", cfg.DurationSec);
                    cfg.Sound = obj.TryGetValue("sound", out object s) && s is bool sb && sb;
                    cfg.DiscoveryPort = (int)Json.GetNumber(obj, "discoveryPort", cfg.DiscoveryPort);
                }
            }
            catch
            {
                // 配置损坏时用默认值，托盘状态会提示未配置
            }
            return cfg;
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
                $"  \"discoveryPort\": {DiscoveryPort}\n" +
                "}\n";
            File.WriteAllText(ConfigPath, json);
        }

        public bool IsConfigured => !string.IsNullOrWhiteSpace(Host);
    }
}
