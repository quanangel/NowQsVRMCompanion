// nowqs.screen capture helper - compiled by plugin.js via in-box csc.exe (first use).
// Subcommands (stdout = single-line JSON):
//   capture region|full <outPath>   region: drag-select overlay (Esc/right-click cancels); full: cursor's screen
//   select                          drag-select overlay, returns rect only (no capture; for recording)
//   bounds                          cursor's screen rect (no capture; for recording)
//   recaudio <outPcm>               WASAPI loopback (system playback) -> raw s16le PCM; stdin 'q' stops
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
                case "recaudio":
                    if (args.Length < 2) return Err("recaudio needs outPath");
                    return RecAudio(args[1]);
                case "audiostate":
                    return AudioState();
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

    // ---------- WASAPI loopback：系统播放声音 -> 原始 s16le PCM（录屏混流用） ----------
    // 共享模式 + AUDCLNT_STREAMFLAGS_LOOPBACK 抓默认播放端点的混音输出；
    // 混音格式（通常 float32/48k/2ch）转 s16le 写盘；首行 JSON 报 rate/channels，stdin 'q' 优雅停止。
    [ComImport, Guid("BCDE0395-E52F-467C-8E3D-C4579291692E")] class MMDeviceEnumeratorCom { }

    [ComImport, Guid("A95664D2-9614-4F35-A746-DE8DB63617E6"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    interface IMMDeviceEnumerator
    {
        [PreserveSig] int EnumAudioEndpoints(int dataFlow, int stateMask, out IntPtr devices);
        [PreserveSig] int GetDefaultAudioEndpoint(int dataFlow, int role, out IntPtr endpoint);
        [PreserveSig] int GetDevice([MarshalAs(UnmanagedType.LPWStr)] string id, out IntPtr device);
        [PreserveSig] int RegisterEndpointNotificationCallback(IntPtr client);
        [PreserveSig] int UnregisterEndpointNotificationCallback(IntPtr client);
    }

    [ComImport, Guid("D666063F-1587-4E43-81F1-B948E807363F"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    interface IMMDevice
    {
        [PreserveSig] int Activate(ref Guid iid, int clsCtx, IntPtr activationParams, out IntPtr iface);
        [PreserveSig] int OpenPropertyStore(int stgmAccess, out IntPtr properties);
        [PreserveSig] int GetId([MarshalAs(UnmanagedType.LPWStr)] out string id);
        [PreserveSig] int GetState(out int state);
    }

    [ComImport, Guid("1CB9AD4C-DBFA-4C32-B178-C2F568A703B2"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    interface IAudioClient
    {
        [PreserveSig] int Initialize(int shareMode, int streamFlags, long hnsBufferDuration, long hnsPeriodicity, IntPtr pFormat, ref Guid audioSessionGuid);
        [PreserveSig] int GetBufferSize(out uint bufferSize);
        [PreserveSig] int GetStreamLatency(out long latency);
        [PreserveSig] int GetCurrentPadding(out int currentPadding);
        [PreserveSig] int IsFormatSupported(int shareMode, IntPtr pFormat, out IntPtr closestMatch);
        [PreserveSig] int GetMixFormat(out IntPtr deviceFormat);
        [PreserveSig] int GetDevicePeriod(out long defaultPeriod, out long minimumPeriod);
        [PreserveSig] int Start();
        [PreserveSig] int Stop();
        [PreserveSig] int Reset();
        [PreserveSig] int SetEventHandle(IntPtr eventHandle);
        [PreserveSig] int GetService(ref Guid iid, out IntPtr iface);
    }

    [ComImport, Guid("C8ADBD64-E71E-48A0-A4DE-185C395CD317"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    interface IAudioCaptureClient
    {
        [PreserveSig] int GetBuffer(out IntPtr dataBuffer, out int numFramesToRead, out uint bufferFlags, out long devicePosition, out long qpcPosition);
        [PreserveSig] int ReleaseBuffer(int numFramesRead);
        [PreserveSig] int GetNextPacketSize(out int numFramesInNextPacket);
    }

    [ComImport, Guid("F294ACFC-3146-4483-A7BF-ADDCA7C260E2"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    interface IAudioRenderClient
    {
        [PreserveSig] int GetBuffer(int numFramesRequested, out IntPtr dataBuffer);
        [PreserveSig] int ReleaseBuffer(int numFramesWritten, uint dwFlags);
    }

    [ComImport, Guid("5CDF2C82-841E-4546-9722-0CF74078229A"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    interface IAudioEndpointVolume
    {
        [PreserveSig] int RegisterControlChangeNotify(IntPtr pNotify);
        [PreserveSig] int UnregisterControlChangeNotify(IntPtr pNotify);
        [PreserveSig] int GetChannelCount(out int pnChannelCount);
        [PreserveSig] int SetMasterVolumeLevel(float fLevelDB, ref Guid pguidEventContext);
        [PreserveSig] int SetMasterVolumeLevelScalar(float fLevel, ref Guid pguidEventContext);
        [PreserveSig] int GetMasterVolumeLevel(out float pfLevelDB);
        [PreserveSig] int GetMasterVolumeLevelScalar(out float pfLevel);
        [PreserveSig] int SetChannelVolumeLevel(uint nChannel, float fLevelDB, ref Guid pguidEventContext);
        [PreserveSig] int SetChannelVolumeLevelScalar(uint nChannel, float fLevel, ref Guid pguidEventContext);
        [PreserveSig] int GetChannelVolumeLevel(uint nChannel, out float pfLevelDB);
        [PreserveSig] int GetChannelVolumeLevelScalar(uint nChannel, out float pfLevel);
        [PreserveSig] int SetMute([MarshalAs(UnmanagedType.Bool)] bool bMute, ref Guid pguidEventContext);
        [PreserveSig] int GetMute([MarshalAs(UnmanagedType.Bool)] out bool pbMute);
        [PreserveSig] int GetVolumeStepInfo(out uint pnStep, out uint pnStepCount);
        [PreserveSig] int VolumeStepUp(ref Guid pguidEventContext);
        [PreserveSig] int VolumeStepDown(ref Guid pguidEventContext);
        [PreserveSig] int QueryHardwareSupport(out uint pdwHardwareSupportMask);
        [PreserveSig] int GetVolumeRange(out float pflVolumeMindB, out float pflVolumeMaxdB, out float pflVolumeIncrementdB);
    }

    // 默认播放端点静音/音量（录屏开始时提示「静音将录到无声」用）
    static int AudioState()
    {
        try
        {
            var enumerator = (IMMDeviceEnumerator)new MMDeviceEnumeratorCom();
            IntPtr devPtr;
            int hr = enumerator.GetDefaultAudioEndpoint(0 /* eRender */, 0 /* eConsole */, out devPtr);
            if (hr < 0) return Err("无默认播放设备（hr=0x" + hr.ToString("X8") + "）");
            var device = (IMMDevice)Marshal.GetObjectForIUnknown(devPtr);
            Marshal.Release(devPtr);
            Guid iidV = typeof(IAudioEndpointVolume).GUID;
            IntPtr vPtr;
            hr = device.Activate(ref iidV, 23 /* CLSCTX_ALL */, IntPtr.Zero, out vPtr);
            if (hr < 0) return Err("激活 IAudioEndpointVolume 失败（hr=0x" + hr.ToString("X8") + "）");
            var vol = (IAudioEndpointVolume)Marshal.GetObjectForIUnknown(vPtr);
            Marshal.Release(vPtr);
            bool mute; float scalar;
            vol.GetMute(out mute);
            vol.GetMasterVolumeLevelScalar(out scalar);
            Console.WriteLine("{\"ok\":true,\"mute\":" + (mute ? "true" : "false") + ",\"vol\":" + scalar.ToString("F3") + "}");
            return 0;
        }
        catch (Exception e) { return Err("audiostate: " + e.Message); }
    }

    [StructLayout(LayoutKind.Sequential, Pack = 1)]
    struct WaveFormatEx
    {
        public ushort wFormatTag;
        public ushort nChannels;
        public uint nSamplesPerSec;
        public uint nAvgBytesPerSec;
        public ushort nBlockAlign;
        public ushort wBitsPerSample;
        public ushort cbSize;
    }

    static int RecAudio(string outPath)
    {
        try
        {
            var enumerator = (IMMDeviceEnumerator)new MMDeviceEnumeratorCom();
            IntPtr devPtr;
            int hr = enumerator.GetDefaultAudioEndpoint(0 /* eRender */, 0 /* eConsole */, out devPtr);
            if (hr < 0) return Err("无默认播放设备（hr=0x" + hr.ToString("X8") + "）");
            var device = (IMMDevice)Marshal.GetObjectForIUnknown(devPtr);
            Marshal.Release(devPtr);
            Guid iidClient = typeof(IAudioClient).GUID;
            IntPtr clientPtr;
            hr = device.Activate(ref iidClient, 23 /* CLSCTX_ALL */, IntPtr.Zero, out clientPtr);
            if (hr < 0) return Err("激活 IAudioClient 失败（hr=0x" + hr.ToString("X8") + "）");
            var client = (IAudioClient)Marshal.GetObjectForIUnknown(clientPtr);
            Marshal.Release(clientPtr);
            IntPtr fmtPtr;
            hr = client.GetMixFormat(out fmtPtr);
            if (hr < 0) return Err("GetMixFormat 失败（hr=0x" + hr.ToString("X8") + "）");
            var wf = (WaveFormatEx)Marshal.PtrToStructure(fmtPtr, typeof(WaveFormatEx));
            int bits = wf.wBitsPerSample;
            bool isFloat = wf.wFormatTag == 3;
            if (wf.wFormatTag == 0xFFFE)
            {
                // WAVEFORMATEXTENSIBLE：SubFormat GUID 在偏移 24（IEEE float=...0003 / PCM=...0001）
                if (wf.cbSize < 22) { Marshal.FreeCoTaskMem(fmtPtr); return Err("混音格式 EXTENSIBLE 但 cbSize 不足"); }
                byte[] gb = new byte[8];
                Marshal.Copy(IntPtr.Add(fmtPtr, 32), gb, 0, 8);
                var sub = new Guid(Marshal.ReadInt32(fmtPtr, 24), Marshal.ReadInt16(fmtPtr, 28), Marshal.ReadInt16(fmtPtr, 30),
                    gb[0], gb[1], gb[2], gb[3], gb[4], gb[5], gb[6], gb[7]);
                isFloat = sub == new Guid("00000003-0000-0010-8000-00aa00389b71");
                if (!isFloat && sub != new Guid("00000001-0000-0010-8000-00aa00389b71"))
                { Marshal.FreeCoTaskMem(fmtPtr); return Err("不支持的混音 SubFormat=" + sub); }
            }
            else if (wf.wFormatTag != 1 && wf.wFormatTag != 3)
            { Marshal.FreeCoTaskMem(fmtPtr); return Err("不支持的混音格式 tag=" + wf.wFormatTag); }
            if (bits != 16 && bits != 32)
            { Marshal.FreeCoTaskMem(fmtPtr); return Err("不支持的混音位深=" + bits); }
            int channels = wf.nChannels;
            uint rate = wf.nSamplesPerSec;
            Guid session = Guid.Empty;
            hr = client.Initialize(0 /* Shared */, 0x00020000 /* LOOPBACK */, 2000000, 0, fmtPtr, ref session);
            Marshal.FreeCoTaskMem(fmtPtr);
            if (hr < 0) return Err("IAudioClient.Initialize 失败（hr=0x" + hr.ToString("X8") + "）");
            Guid iidCap = typeof(IAudioCaptureClient).GUID;
            IntPtr capPtr;
            hr = client.GetService(ref iidCap, out capPtr);
            if (hr < 0) return Err("GetService IAudioCaptureClient 失败（hr=0x" + hr.ToString("X8") + "）");
            var capture = (IAudioCaptureClient)Marshal.GetObjectForIUnknown(capPtr);
            Marshal.Release(capPtr);
            // 保活：共享模式 render 客户端喂静默。否则引擎空闲（静音/无播放）时 loopback 不发包，
            // 录屏将没有音轨；静默流不可闻，不影响用户。失败则降级（空闲期无包）。
            IAudioClient renderClient = null;
            IAudioRenderClient render = null;
            byte[] zeros = null;
            IntPtr rcPtr2;
            if (device.Activate(ref iidClient, 23, IntPtr.Zero, out rcPtr2) >= 0)
            {
                renderClient = (IAudioClient)Marshal.GetObjectForIUnknown(rcPtr2);
                Marshal.Release(rcPtr2);
                IntPtr fmt2;
                if (renderClient.GetMixFormat(out fmt2) >= 0)
                {
                    Guid sess2 = Guid.Empty;
                    if (renderClient.Initialize(0 /* Shared */, 0, 2000000, 0, fmt2, ref sess2) >= 0)
                    {
                        Guid iidR = typeof(IAudioRenderClient).GUID;
                        IntPtr rPtr;
                        if (renderClient.GetService(ref iidR, out rPtr) >= 0)
                        {
                            render = (IAudioRenderClient)Marshal.GetObjectForIUnknown(rPtr);
                            Marshal.Release(rPtr);
                            uint bs;
                            renderClient.GetBufferSize(out bs);
                            zeros = new byte[(int)bs * wf.nBlockAlign];
                            renderClient.Start();
                        }
                    }
                    Marshal.FreeCoTaskMem(fmt2);
                }
            }
            Console.WriteLine("{\"ok\":true,\"rate\":" + rate + ",\"channels\":" + channels + "}");
            bool stop = false;
            var stdinThread = new Thread(delegate()
            {
                try
                {
                    while (!stop)
                    {
                        string line = Console.In.ReadLine();
                        if (line == null || line.Trim() == "q") { stop = true; break; }
                    }
                }
                catch { stop = true; }
            });
            stdinThread.IsBackground = true;
            stdinThread.Start();
            long bytes = 0;
            using (var fs = new FileStream(outPath, FileMode.Create, FileAccess.Write, FileShare.Read))
            {
                hr = client.Start();
                if (hr < 0) return Err("IAudioClient.Start 失败（hr=0x" + hr.ToString("X8") + "）");
                byte[] conv = new byte[channels * 2 * 4096];
                while (!stop)
                {
                    int packet;
                    capture.GetNextPacketSize(out packet);
                    while (packet > 0 && !stop)
                    {
                        IntPtr buf; int frames; uint flags; long dp, qp;
                        hr = capture.GetBuffer(out buf, out frames, out flags, out dp, out qp);
                        if (hr < 0) { stop = true; break; }
                        if (frames > 0)
                        {
                            int need = frames * channels * 2;
                            if (conv.Length < need) conv = new byte[need];
                            if ((flags & 2) != 0) // AUDCLNT_BUFFERFLAGS_SILENT
                            {
                                Array.Clear(conv, 0, need);
                            }
                            else if (isFloat && bits == 32)
                            {
                                for (int i = 0; i < frames * channels; i++)
                                {
                                    float v = BitConverter.ToSingle(BitConverter.GetBytes(Marshal.ReadInt32(buf, i * 4)), 0);
                                    if (v > 1f) v = 1f; else if (v < -1f) v = -1f;
                                    short s = (short)(v * 32767f);
                                    conv[i * 2] = (byte)(s & 0xFF);
                                    conv[i * 2 + 1] = (byte)((s >> 8) & 0xFF);
                                }
                            }
                            else if (bits == 16)
                            {
                                Marshal.Copy(buf, conv, 0, need);
                            }
                            else // int32 PCM
                            {
                                for (int i = 0; i < frames * channels; i++)
                                {
                                    short s = (short)(Marshal.ReadInt32(buf, i * 4) >> 16);
                                    conv[i * 2] = (byte)(s & 0xFF);
                                    conv[i * 2 + 1] = (byte)((s >> 8) & 0xFF);
                                }
                            }
                            fs.Write(conv, 0, need);
                            bytes += need;
                        }
                        capture.ReleaseBuffer(frames);
                        capture.GetNextPacketSize(out packet);
                    }
                    if (render != null)
                    {
                        uint bs; int pad;
                        renderClient.GetBufferSize(out bs);
                        renderClient.GetCurrentPadding(out pad);
                        int avail = (int)(bs - pad);
                        if (avail > 0)
                        {
                            IntPtr rb;
                            if (render.GetBuffer(avail, out rb) >= 0)
                            {
                                Marshal.Copy(zeros, 0, rb, avail * wf.nBlockAlign);
                                render.ReleaseBuffer(avail, 0);
                            }
                        }
                    }
                    Thread.Sleep(10);
                }
                client.Stop();
                if (renderClient != null) { try { renderClient.Stop(); } catch { /* 已退出 */ } }
            }
            Console.WriteLine("{\"ok\":true,\"stopped\":true,\"bytes\":" + bytes + "}");
            return 0;
        }
        catch (Exception e) { return Err("系统声音捕获异常：" + e.Message); }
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