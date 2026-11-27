// nowqs.screen capture helper - compiled by plugin.js via in-box csc.exe (first use).
// Subcommands (stdout = single-line JSON):
//   capture region|full <outPath>   region: drag-select overlay (Esc/right-click cancels); full: cursor's screen
//   copy <imagePath>                image -> clipboard (STA, retries)
//   saveas <imagePath>              SaveFileDialog + copy
// All coordinates are physical pixels (SetProcessDPIAware first).
using System;
using System.Drawing;
using System.Drawing.Imaging;
using System.IO;
using System.Runtime.InteropServices;
using System.Threading;
using System.Windows.Forms;

static class ScreenCap
{
    [DllImport("user32.dll")] static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")] static extern bool GetCursorPos(out POINT p);
    [StructLayout(LayoutKind.Sequential)] struct POINT { public int X; public int Y; }

    [STAThread]
    static int Main(string[] args)
    {
        try
        {
            SetProcessDPIAware();
            if (args.Length < 1) return Err("missing subcommand");
            switch (args[0])
            {
                case "capture":
                    if (args.Length < 3) return Err("capture needs mode and outPath");
                    return Capture(args[1], args[2]);
                case "copy":
                    if (args.Length < 2) return Err("copy needs imagePath");
                    return Copy(args[1]);
                case "saveas":
                    if (args.Length < 2) return Err("saveas needs imagePath");
                    return SaveAs(args[1]);
                default: return Err("unknown subcommand: " + args[0]);
            }
        }
        catch (Exception e) { return Err(e.Message); }
    }

    static string JEsc(string s)
    {
        return (s ?? "").Replace("\\", "\\\\").Replace("\"", "'").Replace("\r", " ").Replace("\n", " ");
    }
    static int Err(string m) { Console.WriteLine("{\"error\":\"" + JEsc(m) + "\"}"); return 1; }

    static int Capture(string mode, string outPath)
    {
        float scale;
        using (var g = Graphics.FromHwnd(IntPtr.Zero)) scale = g.DpiX / 96f;

        Rectangle rect;
        if (mode == "region")
        {
            var vs = SystemInformation.VirtualScreen;
            using (var ov = new Overlay(vs))
            {
                var sel = ov.Run();
                if (!sel.HasValue) { Console.WriteLine("{\"cancel\":true}"); return 0; }
                rect = sel.Value;
            }
        }
        else
        {
            POINT p; GetCursorPos(out p);
            rect = Screen.FromPoint(new Point(p.X, p.Y)).Bounds;
        }

        using (var bmp = new Bitmap(rect.Width, rect.Height))
        using (var gr = Graphics.FromImage(bmp))
        {
            gr.CopyFromScreen(rect.X, rect.Y, 0, 0, bmp.Size);
            bmp.Save(outPath, ImageFormat.Png);
        }

        string fmt = "png";
        long bytes = new FileInfo(outPath).Length;
        // Oversized PNG (>10MB) -> JPEG q90 so base64 stays under the 16MB RPC cap.
        if (bytes > 10485760)
        {
            string jpg = Path.ChangeExtension(outPath, ".jpg");
            using (var img = Image.FromFile(outPath))
            {
                var codec = Array.Find(ImageCodecInfo.GetImageEncoders(), c => c.MimeType == "image/jpeg");
                var ep = new EncoderParameters(1);
                ep.Param[0] = new EncoderParameter(System.Drawing.Imaging.Encoder.Quality, 90L);
                img.Save(jpg, codec, ep);
            }
            File.Delete(outPath);
            outPath = jpg; fmt = "jpeg";
            bytes = new FileInfo(outPath).Length;
        }
        Console.WriteLine("{\"ok\":true,\"x\":" + rect.X + ",\"y\":" + rect.Y +
            ",\"w\":" + rect.Width + ",\"h\":" + rect.Height +
            ",\"scale\":" + scale.ToString("0.###", System.Globalization.CultureInfo.InvariantCulture) +
            ",\"path\":\"" + JEsc(outPath) + "\",\"fmt\":\"" + fmt + "\",\"bytes\":" + bytes + "}");
        return 0;
    }

    static int Copy(string path)
    {
        using (var img = Image.FromFile(path))
        {
            for (int i = 0; i < 5; i++)
            {
                try { Clipboard.SetImage(img); Console.WriteLine("{\"ok\":true}"); return 0; }
                catch { Thread.Sleep(120); }
            }
        }
        return Err("clipboard busy");
    }

    static int SaveAs(string path)
    {
        using (var owner = new Form())
        {
            owner.TopMost = true;
            owner.ShowInTaskbar = false;
            owner.FormBorderStyle = FormBorderStyle.FixedToolWindow;
            owner.WindowState = FormWindowState.Minimized;
            owner.Show();
            using (var d = new SaveFileDialog())
            {
                d.Title = "\u53e6\u5b58\u622a\u5c4f"; // 另存截屏
                d.Filter = "PNG \u56fe\u7247|*.png|JPEG \u56fe\u7247|*.jpg"; // PNG 图片 / JPEG 图片
                d.FileName = Path.GetFileName(path);
                if (d.ShowDialog(owner) == DialogResult.OK)
                {
                    File.Copy(path, d.FileName, true);
                    Console.WriteLine("{\"ok\":true,\"path\":\"" + JEsc(d.FileName) + "\"}");
                    return 0;
                }
            }
        }
        Console.WriteLine("{\"cancel\":true}");
        return 0;
    }

    // Fullscreen dim overlay spanning all monitors; drag to select, Esc/right-click cancels.
    sealed class Overlay : Form
    {
        readonly Rectangle vs;
        Point? start;
        Rectangle? sel;
        Point mouse;
        bool done;

        public Overlay(Rectangle vs)
        {
            this.vs = vs;
            FormBorderStyle = FormBorderStyle.None;
            StartPosition = FormStartPosition.Manual;
            Bounds = vs;
            TopMost = true;
            ShowInTaskbar = false;
            BackColor = Color.Black;
            Opacity = 0.35;
            Cursor = Cursors.Cross;
            KeyPreview = true;
            SetStyle(ControlStyles.AllPaintingInWmPaint | ControlStyles.UserPaint | ControlStyles.OptimizedDoubleBuffer, true);
        }

        public Rectangle? Run()
        {
            Application.Run(this);
            return done ? sel : null;
        }

        protected override void OnShown(EventArgs e) { base.OnShown(e); Activate(); }
        protected override void OnKeyDown(KeyEventArgs e)
        {
            base.OnKeyDown(e);
            if (e.KeyCode == Keys.Escape) Close();
        }
        protected override void OnMouseDown(MouseEventArgs e)
        {
            base.OnMouseDown(e);
            if (e.Button == MouseButtons.Right) { Close(); return; }
            if (e.Button != MouseButtons.Left) return;
            start = new Point(e.X + vs.X, e.Y + vs.Y);
            sel = null;
            Invalidate();
        }
        protected override void OnMouseMove(MouseEventArgs e)
        {
            base.OnMouseMove(e);
            mouse = new Point(e.X, e.Y);
            if (start.HasValue)
            {
                int cx = e.X + vs.X, cy = e.Y + vs.Y;
                sel = Rectangle.FromLTRB(
                    Math.Min(start.Value.X, cx), Math.Min(start.Value.Y, cy),
                    Math.Max(start.Value.X, cx), Math.Max(start.Value.Y, cy));
            }
            Invalidate();
        }
        protected override void OnMouseUp(MouseEventArgs e)
        {
            base.OnMouseUp(e);
            if (e.Button != MouseButtons.Left) return;
            start = null;
            if (sel.HasValue && sel.Value.Width >= 5 && sel.Value.Height >= 5) { done = true; Close(); }
        }
        protected override void OnPaint(PaintEventArgs e)
        {
            base.OnPaint(e);
            var gr = e.Graphics;
            using (var pen = new Pen(Color.FromArgb(160, 255, 255, 255), 1))
            {
                gr.DrawLine(pen, mouse.X, 0, mouse.X, Height);
                gr.DrawLine(pen, 0, mouse.Y, Width, mouse.Y);
            }
            if (!sel.HasValue) return;
            var r = sel.Value;
            int rx = r.X - vs.X, ry = r.Y - vs.Y;
            using (var pen = new Pen(Color.FromArgb(255, 80, 120, 255), 2))
                gr.DrawRectangle(pen, rx, ry, r.Width, r.Height);
            string txt = r.Width + " \u00d7 " + r.Height;
            using (var font = new Font("Segoe UI", 11, FontStyle.Bold))
            {
                var sz = gr.MeasureString(txt, font);
                float tx = rx, ty = ry - sz.Height - 6;
                if (ty < 0) ty = ry + 4;
                using (var bg = new SolidBrush(Color.FromArgb(200, 20, 24, 40)))
                    gr.FillRectangle(bg, tx, ty, sz.Width + 10, sz.Height + 4);
                gr.DrawString(txt, font, Brushes.White, tx + 5, ty + 2);
            }
        }
    }
}