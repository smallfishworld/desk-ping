using System;
using System.Diagnostics;
using System.Drawing;
using System.Reflection;
using System.Windows.Forms;
using Microsoft.Win32;

namespace DeskPing
{
    public class TrayApp : ApplicationContext
    {
        private readonly AgentConfig _cfg;
        private readonly GatewayClient _client;
        private readonly PopupManager _popups;
        private readonly NotifyIcon _tray;
        private readonly ToolStripMenuItem _statusItem;
        private readonly ToolStripMenuItem _historyItem;
        private readonly ToolStripMenuItem _autostartItem;

        public TrayApp()
        {
            _cfg = AgentConfig.Load();
            _popups = new PopupManager(_cfg);
            _client = new GatewayClient(_cfg);
            _client.OnNotify += n =>
            {
                if (_tray.ContextMenuStrip != null)
                    _tray.ContextMenuStrip.BeginInvoke(new Action(() => _popups.Show(n)));
                else
                    _popups.Show(n);
            };
            _client.OnStateChanged += s =>
            {
                if (_tray.ContextMenuStrip != null)
                    _tray.ContextMenuStrip.BeginInvoke(new Action(() => UpdateStatus(s)));
            };

            _statusItem = new ToolStripMenuItem("状态：启动中") { Enabled = false };
            _historyItem = new ToolStripMenuItem("最近通知");
            _autostartItem = new ToolStripMenuItem("开机自启", null, (s, e) => ToggleAutostart())
            {
                Checked = IsAutostartEnabled(),
            };
            var menu = new ContextMenuStrip();
            menu.Items.Add(_statusItem);
            menu.Items.Add(new ToolStripSeparator());
            menu.Items.Add(_historyItem);
            menu.Items.Add(_autostartItem);
            menu.Items.Add(new ToolStripSeparator());
            menu.Items.Add("退出", null, (s, e) => ExitApp());
            menu.Opening += (s, e) => RefreshHistory();

            _tray = new NotifyIcon
            {
                Icon = SystemIcons.Information,
                Text = "DeskPing",
                Visible = true,
                ContextMenuStrip = menu,
            };

            EnsureAutostartOnce();
            _client.Start();
            UpdateStatus(_cfg.IsConfigured ? ConnState.Connecting : ConnState.NotConfigured);
        }

        private void UpdateStatus(ConnState s)
        {
            string text;
            switch (s)
            {
                case ConnState.Connected: text = $"已连接 {_cfg.Host}:{_cfg.Port}（{Environment.UserName}）"; break;
                case ConnState.Connecting: text = "连接中…"; break;
                case ConnState.CertError: text = "证书校验失败，已拒绝连接"; break;
                case ConnState.NotConfigured: text = "未配置网关地址（见同目录 config.json）"; break;
                default: text = "未连接，重连中…"; break;
            }
            _statusItem.Text = "状态：" + text;
            _tray.Text = "DeskPing - " + text;
        }

        private void RefreshHistory()
        {
            _historyItem.DropDownItems.Clear();
            if (_popups.History.Count == 0)
            {
                _historyItem.DropDownItems.Add(new ToolStripMenuItem("（暂无）") { Enabled = false });
                return;
            }
            foreach (var n in _popups.History)
            {
                var item = new ToolStripMenuItem($"{n.ReceivedAt:HH:mm} {n.Title}");
                if (!string.IsNullOrEmpty(n.Url))
                {
                    string url = n.Url;
                    item.Click += (s, e) =>
                    {
                        try { Process.Start(new ProcessStartInfo(url) { UseShellExecute = true }); } catch { }
                    };
                }
                else item.Enabled = false;
                _historyItem.DropDownItems.Add(item);
            }
        }

        private static string ExePath => Assembly.GetExecutingAssembly().Location;

        private bool IsAutostartEnabled()
        {
            using (var key = Registry.CurrentUser.OpenSubKey(@"Software\Microsoft\Windows\CurrentVersion\Run"))
            {
                return key?.GetValue("DeskPing") is string v && v.Contains(ExePath);
            }
        }

        private void EnsureAutostartOnce()
        {
            // 首次运行自动写 HKCU 自启；用户在菜单取消后，以标记文件记住不再自动添加
            string marker = System.IO.Path.Combine(
                System.IO.Path.GetDirectoryName(ExePath) ?? ".", ".autostart-initialized");
            if (System.IO.File.Exists(marker)) return;
            SetAutostart(true);
            try { System.IO.File.WriteAllText(marker, "1"); } catch { }
            _autostartItem.Checked = true;
        }

        private void ToggleAutostart()
        {
            bool enable = !_autostartItem.Checked;
            SetAutostart(enable);
            _autostartItem.Checked = enable;
        }

        private void SetAutostart(bool enable)
        {
            using (var key = Registry.CurrentUser.CreateSubKey(@"Software\Microsoft\Windows\CurrentVersion\Run"))
            {
                if (enable) key.SetValue("DeskPing", $"\"{ExePath}\"");
                else key.DeleteValue("DeskPing", false);
            }
        }

        private void ExitApp()
        {
            _client.Stop();
            _tray.Visible = false;
            _tray.Dispose();
            ExitThread();
        }
    }

    internal static class Program
    {
        [STAThread]
        private static void Main()
        {
            using (var mutex = new System.Threading.Mutex(true, "DeskPingAgentSingleInstance", out bool createdNew))
            {
                if (!createdNew) return; // 已在运行
                Application.EnableVisualStyles();
                Application.SetCompatibleTextRenderingDefault(false);
                Application.Run(new TrayApp());
            }
        }
    }
}
