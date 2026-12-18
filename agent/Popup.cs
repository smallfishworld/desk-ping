using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.Media;
using System.Windows.Forms;

namespace DeskPing
{
    /// <summary>自绘通知卡片：圆角、状态色条、进度条、悬停暂停、滑入动画、不抢焦点。</summary>
    public class PopupForm : Form
    {
        private const int CardWidth = 360;
        private const int Radius = 10;
        private readonly Notification _n;
        private readonly int _durationMs;
        private readonly bool _sticky;
        private readonly Timer _timer = new Timer { Interval = 30 };
        private readonly Timer _animTimer = new Timer { Interval = 15 };
        private int _elapsedMs;
        private bool _hover;
        private int _targetX;
        private float _opacityTarget = 1f;

        public event Action<PopupForm> OnClosed2;

        protected override bool ShowWithoutActivation => true;

        protected override CreateParams CreateParams
        {
            get
            {
                var cp = base.CreateParams;
                cp.ExStyle |= 0x08000000; // WS_EX_NOACTIVATE
                cp.ExStyle |= 0x00000080; // WS_EX_TOOLWINDOW
                cp.ExStyle |= 0x00000008; // WS_EX_TOPMOST
                cp.ClassStyle |= 0x00020000; // CS_DROPSHADOW
                return cp;
            }
        }

        public PopupForm(Notification n, int durationSec)
        {
            _n = n;
            _sticky = NotificationRules.Sticky(n.Level, n.Priority);
            _durationMs = Math.Max(3, durationSec) * 1000;

            FormBorderStyle = FormBorderStyle.None;
            ShowInTaskbar = false;
            TopMost = true;
            StartPosition = FormStartPosition.Manual;
            BackColor = Color.White;
            Font = new Font("Microsoft YaHei UI", 9.5f);
            Width = CardWidth;
            Height = string.IsNullOrEmpty(n.Body) ? 92 : 118;
            Opacity = 0;

            BuildControls();
            ApplyRoundedRegion();

            MouseEnter += (s, e) => _hover = true;
            MouseLeave += (s, e) => _hover = false;
            _timer.Tick += OnTick;
            _animTimer.Tick += OnAnimTick;
        }

        private Color LevelColor()
        {
            switch (_n.Level)
            {
                case "success": return Color.FromArgb(46, 158, 91);
                case "warning": return Color.FromArgb(232, 161, 58);
                case "error": return Color.FromArgb(214, 69, 69);
                default: return Color.FromArgb(58, 123, 213);
            }
        }

        private void BuildControls()
        {
            var bar = new Panel { Left = 0, Top = 0, Width = 5, Height = Height, BackColor = LevelColor() };
            Controls.Add(bar);

            var title = new Label
            {
                Text = _n.Title,
                Font = new Font("Microsoft YaHei UI", 10.5f, FontStyle.Bold),
                ForeColor = Color.FromArgb(30, 30, 30),
                Left = 18, Top = 12, Width = CardWidth - 52, Height = 22,
                AutoEllipsis = true,
            };
            Controls.Add(title);

            var meta = new Label
            {
                Text = $"{_n.App ?? "DeskPing"} · {_n.ReceivedAt:HH:mm}",
                Font = new Font("Microsoft YaHei UI", 8f),
                ForeColor = Color.FromArgb(140, 140, 140),
                Left = 18, Top = Height - 24, Width = 160, Height = 16,
            };
            Controls.Add(meta);

            if (!string.IsNullOrEmpty(_n.Body))
            {
                var body = new Label
                {
                    Text = _n.Body,
                    ForeColor = Color.FromArgb(90, 90, 90),
                    Left = 18, Top = 38, Width = CardWidth - 36, Height = 36,
                    AutoEllipsis = true,
                };
                Controls.Add(body);
            }

            var close = new Label
            {
                Text = "✕",
                Font = new Font("Microsoft YaHei UI", 9f),
                ForeColor = Color.FromArgb(160, 160, 160),
                Left = CardWidth - 28, Top = 8, Width = 20, Height = 20,
                TextAlign = ContentAlignment.MiddleCenter,
                Cursor = Cursors.Hand,
            };
            close.Click += (s, e) => CloseCard();
            Controls.Add(close);

            if (!string.IsNullOrEmpty(_n.Url))
            {
                var open = new Label
                {
                    Text = "打开报告 →",
                    Font = new Font("Microsoft YaHei UI", 9f, FontStyle.Bold),
                    ForeColor = LevelColor(),
                    Left = CardWidth - 108, Top = Height - 26, Width = 92, Height = 20,
                    TextAlign = ContentAlignment.MiddleRight,
                    Cursor = Cursors.Hand,
                };
                open.Click += (s, e) => { OpenUrl(); CloseCard(); };
                Controls.Add(open);
                Cursor = Cursors.Hand;
                Click += (s, e) => { OpenUrl(); CloseCard(); };
                foreach (Control part in Controls)
                {
                    if (part != open && part != close) part.Click += (s, e) => { OpenUrl(); CloseCard(); };
                }
            }

            foreach (Control c in Controls)
            {
                c.MouseEnter += (s, e) => _hover = true;
                c.MouseLeave += (s, e) => _hover = false;
            }
        }

        private void ApplyRoundedRegion()
        {
            using (var path = new GraphicsPath())
            {
                int d = Radius * 2;
                path.AddArc(0, 0, d, d, 180, 90);
                path.AddArc(Width - d, 0, d, d, 270, 90);
                path.AddArc(Width - d, Height - d, d, d, 0, 90);
                path.AddArc(0, Height - d, d, d, 90, 90);
                path.CloseFigure();
                Region = new Region(path);
            }
        }

        public void ShowAt(int x, int y)
        {
            _targetX = x;
            Location = new Point(x + 40, y);
            Show();
            _animTimer.Start();
            if (!_sticky) _timer.Start();
        }

        private void OnAnimTick(object sender, EventArgs e)
        {
            bool done = true;
            if (Left > _targetX) { Left = Math.Max(_targetX, Left - 8); done = false; }
            if (Opacity < _opacityTarget) { Opacity = Math.Min(_opacityTarget, Opacity + 0.12); done = false; }
            if (done) _animTimer.Stop();
        }

        private void OnTick(object sender, EventArgs e)
        {
            if (_hover) return;
            _elapsedMs += _timer.Interval;
            Invalidate(new Rectangle(0, Height - 3, Width, 3));
            if (_elapsedMs >= _durationMs) CloseCard();
        }

        protected override void OnPaint(PaintEventArgs e)
        {
            base.OnPaint(e);
            if (_sticky) return;
            float ratio = 1f - Math.Min(1f, (float)_elapsedMs / _durationMs);
            using (var brush = new SolidBrush(LevelColor()))
            {
                e.Graphics.FillRectangle(brush, 0, Height - 3, Width * ratio, 3);
            }
        }

        private void OpenUrl()
        {
            try { Process.Start(new ProcessStartInfo(_n.Url) { UseShellExecute = true }); }
            catch { }
        }

        public void CloseCard()
        {
            _timer.Stop();
            _animTimer.Stop();
            Close();
            OnClosed2?.Invoke(this);
            Dispose();
        }
    }

    /// <summary>弹窗堆叠管理：最多同屏 3 张，超出排队；按消息 ID 去重；保留最近通知历史。</summary>
    public class PopupManager
    {
        private const int MaxVisible = 3;
        private const int Margin = 16;
        private const int Gap = 10;
        private readonly AgentConfig _cfg;
        private readonly List<PopupForm> _visible = new List<PopupForm>();
        private readonly Queue<Notification> _queue = new Queue<Notification>();
        private readonly DisplayTracker _tracker = new DisplayTracker();
        public readonly List<Notification> History = new List<Notification>();

        public PopupManager(AgentConfig cfg) { _cfg = cfg; }

        public void Show(Notification n)
        {
            if (!_tracker.Enqueue(n.Id, n.Displayed)) return;
            n.Displayed = null;
            History.Insert(0, n);
            if (History.Count > 20) History.RemoveAt(History.Count - 1);
            if (_cfg.EffectiveNotifications.Sound) SystemSounds.Asterisk.Play();

            if (_visible.Count >= MaxVisible) { _queue.Enqueue(n); return; }
            ShowNow(n);
        }

        private void ShowNow(Notification n)
        {
            var form = new PopupForm(n, _cfg.EffectiveNotifications.DurationSec);
            form.OnClosed2 += f =>
            {
                _visible.Remove(f);
                Relayout();
                if (_queue.Count > 0 && _visible.Count < MaxVisible) ShowNow(_queue.Dequeue());
            };
            _visible.Add(form);
            var area = Screen.PrimaryScreen.WorkingArea;
            int x = area.Right - form.Width - Margin;
            int y = area.Bottom - Margin;
            foreach (var f in _visible) y -= f.Height + Gap;
            y += Gap;
            form.ShowAt(x, y);
            _tracker.Displayed(n.Id);
        }

        private void Relayout()
        {
            var area = Screen.PrimaryScreen.WorkingArea;
            int y = area.Bottom - Margin;
            foreach (var f in _visible)
            {
                y -= f.Height + Gap;
                f.Top = y + Gap;
            }
        }
    }
}
