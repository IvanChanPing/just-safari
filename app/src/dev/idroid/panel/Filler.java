// SPDX-License-Identifier: GPL-3.0-or-later

package dev.idroid.panel;

import android.content.Context;
import android.util.Log;

import java.io.File;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;

/**
 * Just Safari: `libfwprep.so cachefill` (tools/fwprep/filler.go) beside a running iOS. A phone install (tools/fwprep/
 * phoneinstall.go) leaves out what Safari was not seen to read; ikernel asks this process for it when iOS touches it, and it
 * reads it from Apple's IPSW by range. Started before every boot (Kernel.boot) and again whenever it ends while iOS may run:
 * ikernel waits two minutes for it. It opens the IPSW at the first request only, so iOS starts without a network too.
 * Like iOS's processes it outlives this app's own process; the next one it starts waits for the old one to end (a lock in
 * the firmware directory), so there is no need to look for it. Log: files/filler.log, sent with iOS's (sendLogs).
 */
final class Filler {
    private static final String TAG = "iDroid";
    /** In every root of a phone install (phoneinstall.go phoneInstallMark). */
    private static final String MARK = "root/System/Library/Caches/idroid/phone-install";
    private static final String SOCKET =
            "root/private/preboot/Cryptexes/OS/System/Library/Caches/com.apple.dyld/lazyfill.sock";
    /** Safari has run in this root before (Setup.firstBoot); beside home-ready, which each boot removes. */
    static final String STARTED = "root/private/var/idroid/safari-started";
    /** When iOS's and this process's logs are sent after a start: Safari's first screen, and a page or two later. */
    private static final long[] SEND_AFTER_MS = {90_000L, 300_000L, 900_000L};

    private static int generation;  // of start and stop: a keeper of an earlier one ends

    private Filler() { }

    /** Serves the current device's system from now on, if it is a phone install. Does not wait. */
    static void start(Context context) {
        final Context c = context.getApplicationContext();
        final Device device = Device.current(c);
        final File home = Kernel.home(c);
        if (device != Device.PHONE || !new File(home, MARK).isFile()) return;
        final int mine;
        synchronized (Filler.class) { mine = ++generation; }
        Thread keeper = new Thread(() -> keep(c, device, home, mine), "filler");
        keeper.setDaemon(true);
        keeper.start();
        Thread ready = new Thread(() -> sayReady(home, mine), "safari-ready");
        ready.setDaemon(true);
        ready.start();
        Thread sender = new Thread(() -> sendLogs(c, home, mine), "filler-logs");
        sender.setDaemon(true);
        sender.start();
    }

    /** No longer started again; Kernel.killAll ends the process. */
    static synchronized void stop() {
        ++generation;
    }

    private static synchronized boolean current(int mine) {
        return generation == mine;
    }

    private static void keep(Context c, Device device, File home, int mine) {
        File log = new File(home, "filler.log");
        boolean first = true;
        while (current(mine)) {
            try {
                ProcessBuilder b = new ProcessBuilder(c.getApplicationInfo().nativeLibraryDir + "/libfwprep.so", "cachefill",
                        "-remote-ipsw", device.ipswUrl,
                        "-work", FirmwareDownload.dir(c).getPath(),
                        "-socket", new File(home, SOCKET).getPath())
                        .directory(home)
                        .redirectErrorStream(true)
                        .redirectOutput(first ? ProcessBuilder.Redirect.to(log) : ProcessBuilder.Redirect.appendTo(log));
                first = false;
                int exit = b.start().waitFor();
                if (current(mine)) Log.w(TAG, "the filler ended (" + exit + "): starting it again");
                Thread.sleep(1000);
            } catch (IOException e) {
                Log.e(TAG, "cannot start the filler", e);
                Kernel.sendLog(c, log, "just-safari-boot", "cannot start the filler: " + e);
                return;
            } catch (InterruptedException e) {
                return;
            }
        }
    }

    /**
     * The app keeps its splash, and touches from iOS, until var/idroid/home-ready is there (HomeReady), which iDroid's daemon
     * in iOS writes when SpringBoard has started. There is no SpringBoard here: Safari's process is the sign instead (iOS's
     * processes are this app's, named as iOS names them).
     */
    private static void sayReady(File home, int mine) {
        File dir = new File(home, "root/private/var/idroid"), file = new File(dir, "home-ready");
        try {
            while (current(mine)) {
                Thread.sleep(1000);
                if (file.exists()) return;  // said already, for an iOS that outlived the app
                if (!safariRuns()) continue;
                dir.mkdirs();
                if (current(mine) && file.createNewFile()) Log.i(TAG, "Safari runs: ready");
                new File(home, STARTED).createNewFile();
            }
        } catch (InterruptedException e) {
            // the app ends
        } catch (IOException e) {
            Log.e(TAG, "cannot say that iOS is ready", e);
        }
    }

    private static boolean safariRuns() {
        File[] entries = new File("/proc").listFiles();
        if (entries == null) return false;
        int uid = android.os.Process.myUid();
        for (File e : entries) {
            if (!Character.isDigit(e.getName().charAt(0))) continue;
            try {
                if (android.system.Os.stat(e.getPath()).st_uid != uid) continue;
                if (new String(Files.readAllBytes(new File(e, "comm").toPath()), StandardCharsets.UTF_8).trim()
                        .equals("MobileSafari")) return true;
            } catch (IOException | android.system.ErrnoException x) {
                // gone meanwhile
            }
        }
        return false;
    }

    /** What a start that went well looked like, and which files the install's list missed: nobody has to fetch the logs. */
    private static void sendLogs(Context c, File home, int mine) {
        long slept = 0;
        for (long at : SEND_AFTER_MS) {
            try {
                Thread.sleep(at - slept);
            } catch (InterruptedException e) {
                return;
            }
            slept = at;
            if (!current(mine)) return;
            String when = at / 1000 + " s after the start, " + Setup.freeStorage(c) / 1_000_000 + " MB free";
            Kernel.sendLog(c, new File(home, "ikernel.log"), "just-safari-boot", when);
            Kernel.sendLog(c, new File(home, "filler.log"), "just-safari-filler", when);
            Kernel.sendLog(c, new File(home, "gpu-host.log"), "just-safari-gpu", when);
        }
    }

    /** Whether /proc/PID is a filler: libfwprep.so runs other work as well (an install, `fwprep job`). */
    static boolean is(int pid, String exe) {
        if (!exe.endsWith("/libfwprep.so")) return false;
        try {
            String[] args = new String(Files.readAllBytes(new File("/proc/" + pid + "/cmdline").toPath()),
                    StandardCharsets.UTF_8).split("\0");
            return args.length > 1 && args[1].equals("cachefill");
        } catch (IOException | RuntimeException e) {
            return false;
        }
    }
}
