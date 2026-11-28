// nowqs.screen capture helper - compiled by plugin.js via in-box csc.exe (first use).
// Subcommands (stdout = single-line JSON):
//   capture region|full <outPath>   region: drag-select overlay (Esc/right-click cancels); full: cursor's screen
//   select                          drag-select overlay, returns rect only (no capture; for recording)
//   bounds                          cursor's screen rect (no capture; for recording)
//   copy <imagePath>                image -> clipboard (STA, retries)
//   copytext <textFilePath>         UTF-8 text file -> clipboard (STA, retries)
//   saveas <imagePath>              SaveFileDialog + copy
//   ocr <imagePath>                 Windows offline OCR -> {lang,text}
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
            // stdout 固定 UTF-8（Node 侧按 utf8 读；重定向时默认随系统代码页会乱码）。
            // winexe 无控制台，设 Console.OutputEncoding 会抛句柄无效，故直接包装输出流。
            Console.SetOut(new StreamWriter(Console.OpenStandardOutput(), new System.Text.UTF8Encoding(false)) { AutoFlush = true });
            SetProcessDPIAware();
            if (args.Length < 1) return Err("missing subcommand");
            switch (args[0])
            {
                case "capture":
                    if (args.Length < 3) return Err("capture needs mode and outPath");
                    return Capture(args[1], args[2]);
                case "select":
                    return Select();
                case "bounds":
                    return Bounds();
                case "copy":
                    if (args.Length < 2) return Err("copy needs imagePath");
                    return Copy(args[1]);
                case "copytext":
                    if (args.Length < 2) return Err("copytext needs textFilePath");
                    return CopyText(args[1]);
                case "saveas":
                    if (args.Length < 2) return Err("saveas needs imagePath");
                    return SaveAs(args[1]);
                case "ocr":
                    if (args.Length < 2) return Err("ocr needs imagePath");
                    return Ocr(args[1]);
                default: return Err("unknown subcommand: " + args[0]);
            }
        }
        catch (Exception e) { return Err(e.Message); }
    }

    static string JEsc(string s)
    {
        return (s ?? "").Replace("\\", "\\\\").Replace("\"", "'").Replace("\r", " ").Replace("\n", " ");
    }
    static string JEscMl(string s)
    {
        return (s ?? "").Replace("\\", "\\\\").Replace("\"", "'").Replace("\r", "").Replace("\n", "\\n");
    }
    static int Err(string m) { Console.WriteLine("{\"error\":\"" + JEsc(m) + "\"}"); return 1; }

    // Windows offline OCR (WinRT, follows system language packs). Oversized images
    // are downscaled to OcrEngine.MaxImageDimension before recognition.
    // Async awaited via Completed handlers: split WinMetadata winmds on some machines
    // lack the unified "Windows" assembly that System.Runtime.WindowsRuntime expects.
    static T Await<T>(Windows.Foundation.IAsyncOperation<T> op)
    {
        var tcs = new System.Threading.Tasks.TaskCompletionSource<T>();
        op.Completed = (o, s) =>
        {
            if (s == Windows.Foundation.AsyncStatus.Completed) tcs.TrySetResult(o.GetResults());
            else if (s == Windows.Foundation.AsyncStatus.Error) tcs.TrySetException(o.ErrorCode);
            else tcs.TrySetCanceled();
        };
        return tcs.Task.GetAwaiter().GetResult();
    }

    static int Ocr(string path)
    {
        path = Path.GetFullPath(path); // WinRT 不接受正斜杠/相对路径
        var engine = Windows.Media.Ocr.OcrEngine.TryCreateFromUserProfileLanguages();
        if (engine == null) return Err("OCR engine unavailable (system language pack missing)");
        var file = Await(Windows.Storage.StorageFile.GetFileFromPathAsync(path));
        using (var stream = Await(file.OpenAsync(Windows.Storage.FileAccessMode.Read)))
        {
            var decoder = Await(Windows.Graphics.Imaging.BitmapDecoder.CreateAsync(stream));
            int ow = (int)decoder.OrientedPixelWidth, oh = (int)decoder.OrientedPixelHeight;
            var transform = new Windows.Graphics.Imaging.BitmapTransform();
            int maxDim = (int)Windows.Media.Ocr.OcrEngine.MaxImageDimension;
            if (Math.Max(ow, oh) > maxDim)
            {
                double k = (double)maxDim / Math.Max(ow, oh);
                transform.ScaledWidth = (uint)(ow * k);
                transform.ScaledHeight = (uint)(oh * k);
            }
            var sb = Await(decoder.GetSoftwareBitmapAsync(
                Windows.Graphics.Imaging.BitmapPixelFormat.Bgra8,
                Windows.Graphics.Imaging.BitmapAlphaMode.Premultiplied,
                transform,
                Windows.Graphics.Imaging.ExifOrientationMode.IgnoreExifOrientation,
                Windows.Graphics.Imaging.ColorManagementMode.DoNotColorManage
            ));
            var result = Await(engine.RecognizeAsync(sb));
            var text = new System.Text.StringBuilder();
            foreach (var line in result.Lines) text.AppendLine(line.Text);
            Console.WriteLine("{\"ok\":true,\"lang\":\"" + JEsc(engine.RecognizerLanguage.LanguageTag) +
                "\",\"text\":\"" + JEscMl(text.ToString()) + "\"}");
            return 0;
        }
    }

    static Rectangle CursorScreenRect()
    {
        POINT p; GetCursorPos(out p);
        return Screen.FromPoint(new Point(p.X, p.Y)).Bounds;
    }

    static bool TrySelectRect(out Rectangle rect)
    {
        var vs = SystemInformation.VirtualScreen;
        using (var ov = new Overlay(vs))
        {
            var sel = ov.Run();
            if (!sel.HasValue) { rect = Rectangle.Empty; return false; }
            rect = sel.Value;
            return true;
        }
    }

    static int RectJson(Rectangle r)
    {
        Console.WriteLine("{\"ok\":true,\"x\":" + r.X + ",\"y\":" + r.Y + ",\"w\":" + r.Width + ",\"h\":" + r.Height + "}");
        return 0;
    }

    // Selection overlay only (recording region); Esc/right-click cancels.
    static int Select()
    {
        Rectangle r;
        if (!TrySelectRect(out r)) { Console.WriteLine("{\"cancel\":true}"); return 0; }
        return RectJson(r);
    }

    // Cursor's screen bounds (recording full); no capture.
    static int Bounds()
    {
        return RectJson(CursorScreenRect());
    }

    static int Capture(string mode, string outPath)
    {
        float scale;
        using (var g = Graphics.FromHwnd(IntPtr.Zero)) scale = g.DpiX / 96f;

        Rectangle rect;
        if (mode == "region")
        {
            if (!TrySelectRect(out rect)) { Console.WriteLine("{\"cancel\":true}"); return 0; }
        }
        else
        {
            rect = CursorScreenRect();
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

    static int CopyText(string path)
    {
        var text = File.ReadAllText(path, System.Text.Encoding.UTF8);
        if (text.Length == 0) return Err("empty text");
        for (int i = 0; i < 5; i++)
        {
            try { Clipboard.SetText(text); Console.WriteLine("{\"ok\":true}"); return 0; }
            catch { Thread.Sleep(120); }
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