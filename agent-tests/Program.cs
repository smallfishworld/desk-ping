using System;
using System.IO;
using DeskPing;

internal static class Program
{
    private static int _passed;
    private static int _failed;

    private static void Check(string name, bool cond)
    {
        if (cond) { _passed++; Console.WriteLine($"PASS {name}"); }
        else { _failed++; Console.WriteLine($"FAIL {name}"); }
    }

    private static int Main()
    {
        var tracker = new DisplayTracker();
        int acknowledgements = 0;
        Check("排队不提前确认", tracker.Enqueue("pending", () => acknowledgements += 10) && acknowledgements == 0);
        Check("断线重投替换待显示的确认", !tracker.Enqueue("pending", () => acknowledgements++) && acknowledgements == 0);
        tracker.Displayed("pending");
        Check("显示后仅确认最新连接", acknowledgements == 1);
        Check("重复投递仅确认", !tracker.Enqueue("pending", () => acknowledgements++) && acknowledgements == 2);
        for (int i = 0; i < 501; i++)
        {
            tracker.Enqueue(i.ToString(), null);
            tracker.Displayed(i.ToString());
        }
        Check("历史滚动保留最近 ID", !tracker.Enqueue("500", null) && tracker.Enqueue("0", null));
        Check("普通提醒自动消失，高优先级常驻", !NotificationRules.Sticky("info", "normal") &&
            NotificationRules.Sticky("info", "high") && NotificationRules.Sticky("error", "normal"));
        Check("仅允许网页链接", NotificationRules.ReportUrl("https://review.local/r/1") != null &&
            NotificationRules.ReportUrl("relative") == null && NotificationRules.ReportUrl("file:///example") == null);
        Check("迁移地址检查", NotificationRules.ValidAddress("example.local", 443) && !NotificationRules.ValidAddress("", 0));

        // 协议 notify 消息解析
        var obj = Json.ParseObject(
            "{\"type\":\"notify\",\"v\":1,\"id\":\"abc-123\",\"app\":\"code-review-hub\"," +
            "\"title\":\"评审发现问题\",\"body\":\"第1行\\n第2行 \\\"引号\\\"\",\"url\":\"http://hub/r/9\"," +
            "\"level\":\"warning\",\"priority\":\"normal\",\"createdAt\":1734500000000,\"expiresAt\":null}");
        Check("type 解析", Json.GetString(obj, "type") == "notify");
        Check("中文标题", Json.GetString(obj, "title") == "评审发现问题");
        Check("转义换行与引号", Json.GetString(obj, "body") == "第1行\n第2行 \"引号\"");
        Check("null 字段", Json.GetString(obj, "expiresAt") == null);
        Check("数字字段", Json.GetNumber(obj, "createdAt") == 1734500000000d);
        Check("缺失字段回退", Json.GetString(obj, "nope", "fallback") == "fallback");

        // unicode 转义
        var u = Json.ParseObject("{\"t\":\"\\u8bc4\\u5ba1\"}");
        Check("unicode 转义", Json.GetString(u, "t") == "评审");

        // 未知嵌套字段跳过（协议向前兼容）
        var nested = Json.ParseObject("{\"type\":\"notify\",\"actions\":[{\"id\":\"open\"}],\"title\":\"x\"}");
        Check("嵌套字段跳过后继续解析", Json.GetString(nested, "title") == "x");

        // Escape 往返
        string original = "a\"b\\c\nd\te";
        var round = Json.ParseObject("{\"v\":\"" + Json.Escape(original) + "\"}");
        Check("Escape 往返", Json.GetString(round, "v") == original);

        // 空/坏输入不抛异常
        Check("空输入", Json.ParseObject("").Count == 0);
        Check("坏输入", Json.ParseObject("not json").Count == 0);

        // 配置保存/加载往返（写到临时目录旁的 config.json 再恢复）
        string configPath = AgentConfig.ConfigPath;
        string backup = File.Exists(configPath) ? File.ReadAllText(configPath) : null;
        try
        {
            var cfg = new AgentConfig
            {
                Host = "deskping.corp.local",
                Port = 9443,
                UseTls = true,
                Fingerprint = "AB12CD",
                DurationSec = 10,
                Sound = true,
                DiscoveryPort = 49321,
            };
            cfg.Save();
            var loaded = AgentConfig.Load();
            Check("配置往返 host", loaded.Host == "deskping.corp.local");
            Check("配置往返 port", loaded.Port == 9443);
            Check("配置往返 fingerprint", loaded.Fingerprint == "AB12CD");
            Check("配置往返 duration", loaded.DurationSec == 10);
            Check("配置往返 sound", loaded.Sound);
            Check("IsConfigured", loaded.IsConfigured);
        }
        finally
        {
            if (backup != null) File.WriteAllText(configPath, backup);
            else if (File.Exists(configPath)) File.Delete(configPath);
        }

        Console.WriteLine($"结果：{_passed} 通过，{_failed} 失败");
        return _failed == 0 ? 0 : 1;
    }
}
