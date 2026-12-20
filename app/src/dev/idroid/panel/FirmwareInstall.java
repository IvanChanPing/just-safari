// SPDX-License-Identifier: GPL-3.0-or-later

package dev.idroid.panel;

import android.content.Context;
import android.net.Uri;
import android.net.LocalSocket;
import android.net.LocalSocketAddress;
import java.io.FileDescriptor;
import java.util.UUID;
import android.os.ParcelFileDescriptor;
import android.system.Os;
import android.system.OsConstants;
import android.util.Log;

import java.io.BufferedReader;
import java.io.File;
import java.io.IOException;
import java.io.InputStreamReader;

/**
 * The downloaded firmware made into the root iOS boots: libfwprep.so (tools/fwprep, a
 * program named as a library like ikernel) decrypts the two images as it reads them,
 * unpacks them, prepares the shared cache, writes the IOKit registry and makes the Data
 * volume, in files/root.new; that becomes files/root when it is all there. An install
 * from the box keeps root.box for the next attempt. Run by DownloadService after the download.
 */
final class FirmwareInstall {
    private static final String TAG = "iDroid";

    /**
     * The steps fwprep reports, with their weight in the whole (bytes it writes, or the
     * like): the System volume and the cryptex are what take the time. The two sizes are
     * the firmware's (Device.installWeights).
     */
    private static final String[] STEPS = {"system", "cryptex", "cache", "registry", "data"};
    /** The weights of the install under way, or of the last: the Device's (a watch has no cryptex step). */
    private static volatile long[] weights = Device.PHONE.installWeights;

    static long total() {
        long t = 0;
        for (long w : weights) t += w;
        return t;
    }

    enum Phase { IDLE, RUNNING, DONE, FAILED }

    static final class Status {
        volatile Phase phase = Phase.IDLE;
        volatile int step = -1;     // index in STEPS
        volatile long done;         // in total()'s units
        volatile long startedAt;    // System.nanoTime()
        volatile String error;
        volatile long received;
        volatile long streamSize;
        volatile int packing, packCount;
    }

    static final Status status = new Status();

    private final Context context;
    private final Uri local;
    private final boolean selective;
    private final String boxCode;
    private volatile Process process;
    private volatile boolean stopped;

    FirmwareInstall(Context c) {
        this(c, null, false, null);
    }

    FirmwareInstall(Context c, Uri local, boolean selective, String boxCode) {
        this.boxCode = boxCode;
        this.selective = selective;
        context = c.getApplicationContext();
        this.local = local;
    }

    // Only the stream uses this directory. The ordinary extraction and cleanup
    // paths own root.new and must never discard completed stream chunks.
    static File boxDir(Context c) {
        return new File(Kernel.home(c), "root.box");
    }

    static File staging(Context c) {
        return FirmwareStaging.dir(Kernel.home(c));
    }

    /** The step under way, as its name in fwprep's terms, or null. */
    static String stepName() {
        int s = status.step;
        return s >= 0 && s < STEPS.length ? STEPS[s] : null;
    }

    static String progressDetail(Context c) {
        if (status.phase == Phase.RUNNING) {
            if (status.streamSize > 0)
                return c.getString(R.string.js_saved, Setup.bytes(status.received), Setup.bytes(status.streamSize));
            if (status.packing > 0)
                return c.getString(R.string.js_packing, status.packing, status.packCount);
            if (status.received >= 0)
                return c.getString(R.string.js_received, Setup.bytes(status.received));
            long done = status.done, total = total();
            double elapsed = (System.nanoTime() - status.startedAt) / 1e9;
            if (elapsed >= 10 && done > 0 && done >= total / 100.0 && done < total) {
                // Use the average since the start because fwprep reports progress unevenly.
                double left = elapsed * (total - done) / done;
                if (left <= 24 * 60 * 60)
                    return c.getString(R.string.time_left, Setup.duration(c, (long) left));
            }
        }
        return c.getString(R.string.install_keep_open);
    }

    void stop() {
        stopped = true;
        Process p = process;
        if (p != null) p.destroyForcibly();
    }

    /** Runs the install to its end; returns whether the root is in place. */
    boolean run() {
        final Device device = Device.current(context);
        final long[] WEIGHTS = weights = device.installWeights;
        status.step = -1;
        status.done = 0;
        status.packing = status.packCount = 0;
        status.streamSize = 0;
        status.received = selective ? 0 : -1;
        status.startedAt = System.nanoTime();
        status.error = null;
        status.phase = Phase.RUNNING;
        File home = Kernel.home(context), root = new File(home, "root"), staging = boxCode == null ? staging(context) : boxDir(context);
        String libs = context.getApplicationInfo().nativeLibraryDir;
        String lastError = null;
        File socketPath = local == null ? null : new File(home, "ipsw-" + UUID.randomUUID().toString().substring(0, 12) + ".sock");
        try (ParcelFileDescriptor fd = local == null ? null : context.getContentResolver().openFileDescriptor(local, "r")) {
            if (local != null && fd == null) throw new IOException("Cannot open local IPSW");
            ProcessBuilder b = new ProcessBuilder(libs + "/libfwprep.so", "install",
                    "-firmware", FirmwareDownload.dir(context).getPath(),
                    "-root", staging.getPath(),
                    "-ikernel", libs + "/libikernel.so",
                    "-device", device.model)
                    .directory(home)
                    .redirectError(new File(home, "fwprep.log"));
            // Use the signed helper only for a new selective installation.
            // A missing packer fails setup before any firmware request.
            if (boxCode != null) {
                b.command().add("-box");
            } else if (selective) {
                File helper = new File(libs, "libsafaripack.so");
                if (!helper.canExecute()) throw new IOException("Safari storage helper unavailable");
                b.command().add("-safari");
                b.command().add("-safari-pack");
                b.command().add(helper.getAbsolutePath());
            }
            if (fd != null) {
                try { Os.lseek(fd.getFileDescriptor(), 0, OsConstants.SEEK_SET); }
                catch (android.system.ErrnoException e) { throw new IOException("Select a local, seekable IPSW file", e); }
                b.command().add("-local-ipsw");
                b.command().add("-local-ipsw-socket");
                b.command().add(socketPath.getAbsolutePath());
            }
            process = b.start();
            if (stopped) process.destroyForcibly();
            if (boxCode != null && !stopped) {
                try (java.io.OutputStream pipe = process.getOutputStream()) {
                    pipe.write(boxCode.getBytes(java.nio.charset.StandardCharsets.US_ASCII));
                }
            }
            if (fd != null && !stopped) sendFirmwareFd(socketPath, fd);
            long base = 0;
            boolean finished = false;
            try (BufferedReader r = new BufferedReader(new InputStreamReader(process.getInputStream()))) {
                for (String line; (line = r.readLine()) != null; ) {
                    String[] w = line.split(" ", 3);
                    if (boxCode != null && w[0].equals("stream") && w.length == 3) {
                        status.received = Long.parseLong(w[1]);
                        status.streamSize = Long.parseLong(w[2]);
                        status.done = (long) ((double) status.received / status.streamSize * (total() - WEIGHTS[3] - WEIGHTS[4]));
                    } else if (selective && w[0].equals("packing") && w.length == 3) {
                        status.packCount = Integer.parseInt(w[2]);
                        status.packing = Integer.parseInt(w[1]);
                    } else if (selective && w[0].equals("transfer") && w.length == 2) {
                        status.received = Math.max(status.received, Long.parseLong(w[1]));
                    } else if (w[0].equals("step") && w.length > 1) {
                        // Packing is part of extraction. Restore ordinary step
                        // labels for cache publication, registry and formatting.
                        status.packing = 0;
                        if (boxCode != null && w[1].equals("registry")) {
                            base = status.done;
                            status.streamSize = 0;
                            status.received = -1;
                        }
                        if (status.step >= 0) base += WEIGHTS[status.step];
                        status.step = indexOf(w[1]);
                        if (w[1].equals("done")) finished = true;
                        status.done = base;
                    } else if (w[0].equals("progress") && w.length > 2 && status.step >= 0) {
                        long a = Long.parseLong(w[1]), t = Long.parseLong(w[2].split(" ")[0]);
                        long weight = WEIGHTS[status.step];
                        // Unpacking reports bytes written (and files); the others "n of t".
                        long part = status.step <= 1 ? Math.min(a, weight) : (t > 0 ? (long) (weight * ((double) a / t)) : 0);
                        status.done = base + part;
                    } else if (w[0].equals("error")) {
                        lastError = line.substring(6);
                    }
                }
            }
            int exit = process.waitFor();
            if (stopped) {
                status.phase = Phase.IDLE;
                return false;
            }
            if (exit != 0 || !finished) throw new IOException(lastError != null ? lastError : "fwprep exited with " + exit);
            if (boxCode != null && Kernel.hasFirmware(context)) throw new IOException("Safari already installed");
            AndroidFolder.stop(device);
            GuestFiles.cancelAppCryptexBackfill(root);
            if (root.exists() && !deleteTree(root)) throw new IOException("cannot remove the old " + root);
            if (!staging.renameTo(root)) throw new IOException("cannot rename " + staging);
            if (selective) releaseSafariDownload(home);
            if (boxCode != null) context.getSharedPreferences("stream", 0).edit().clear().apply();
            status.done = total();
            status.phase = Phase.DONE;
            Log.i(TAG, "firmware installed");
            return true;
        } catch (IOException | InterruptedException | RuntimeException e) {
            Log.e(TAG, "firmware install failed (files/fwprep.log)", e);
            String message = stopped || selective ? null : integrityError(device, lastError);
            status.error = message != null ? message : context.getString(R.string.install_failed, e.getMessage());
            status.phase = stopped ? Phase.IDLE : Phase.FAILED;
            if (!stopped) sendFailureReport(context, new File(home, "fwprep.log"), status.error);
            return false;
        } finally {
            Process p = process;
            if (p != null && p.isAlive()) {
                p.destroyForcibly();
                try { p.waitFor(); } catch (InterruptedException e) { Thread.currentThread().interrupt(); }
            }
            process = null;
            if (socketPath != null) socketPath.delete();
            if (local != null || selective)
                new File(FirmwareDownload.dir(context), device.deviceTree() + ".local").delete();
            // fwprep starts again from an empty staging, so what it unpacked is of no use once it
            // fails: free it, or the guide's storage check counts it against the retry.
            if (boxCode == null && status.phase != Phase.DONE) deleteTree(staging);
        }
    }

    /**
     * Setup failures reach the developer without the user fetching logs: the end of this run's
     * fwprep.log (fwprep truncates it per run; it holds ikernel/newfs_apfs output) is posted to
     * the project's log collector on a background thread. Best effort, bounded to 256 KiB.
     */
    /** Sent when Android redelivers a box stream after the process died: the recorded exit reasons. */
    static void sendRestartReport(Context context) {
        StringBuilder why = new StringBuilder("restart after process death\n");
        if (android.os.Build.VERSION.SDK_INT >= android.os.Build.VERSION_CODES.R) {
            android.app.ActivityManager am = context.getSystemService(android.app.ActivityManager.class);
            for (android.app.ApplicationExitInfo e : am.getHistoricalProcessExitReasons(null, 0, 5))
                why.append("exit ").append(e.getTimestamp()).append(" reason=").append(e.getReason())
                        .append(" status=").append(e.getStatus()).append(" importance=").append(e.getImportance())
                        .append(" pss=").append(e.getPss()).append(" rss=").append(e.getRss())
                        .append(" process=").append(e.getProcessName()).append(" ").append(e.getDescription()).append('\n');
        }
        sendFailureReport(context, null, why.toString());
    }

    private static void sendFailureReport(Context context, File log, String error) {
        new Thread(() -> {
            try {
                byte[] tail = new byte[0];
                if (log != null && log.isFile()) {
                    try (java.io.RandomAccessFile f = new java.io.RandomAccessFile(log, "r")) {
                        long len = f.length(), from = Math.max(0, len - 262144);
                        tail = new byte[(int) (len - from)];
                        f.seek(from);
                        f.readFully(tail);
                    }
                }
                String version = context.getPackageManager().getPackageInfo(context.getPackageName(), 0).versionName;
                java.net.HttpURLConnection c = (java.net.HttpURLConnection) new java.net.URL(
                        "https://204-168-163-118.sslip.io/imelog/just-safari-setup").openConnection();
                c.setConnectTimeout(15000);
                c.setReadTimeout(15000);
                c.setDoOutput(true);
                c.setRequestMethod("POST");
                c.setRequestProperty("X-Device", android.os.Build.MANUFACTURER + " " + android.os.Build.MODEL
                        + " Android " + android.os.Build.VERSION.RELEASE);
                try (java.io.OutputStream o = c.getOutputStream()) {
                    o.write(("version " + version + "\nerror " + error + "\n---- fwprep.log tail\n")
                            .getBytes(java.nio.charset.StandardCharsets.UTF_8));
                    o.write(tail);
                }
                Log.i(TAG, "failure report sent: HTTP " + c.getResponseCode());
                c.disconnect();
            } catch (Exception e) {
                Log.w(TAG, "failure report not sent", e);
            }
        }, "setup-report").start();
    }

    // Keep retry data through cancellation, failed installs and uncertain publication.
    private void releaseSafariDownload(File home) {
        try {
            FileDescriptor dir = Os.open(home.getPath(), OsConstants.O_RDONLY | OsConstants.O_NOFOLLOW
                    | OsConstants.O_NONBLOCK | OsConstants.O_CLOEXEC, 0);
            try {
                if (!OsConstants.S_ISDIR(Os.fstat(dir).st_mode)) {
                    Log.w(TAG, "Keeping Safari download because the install parent is not a directory");
                    return;
                }
                Os.fsync(dir);
            } finally {
                Os.close(dir);
            }
        } catch (android.system.ErrnoException e) {
            Log.w(TAG, "Keeping Safari download because the install directory did not sync", e);
            return;
        }
        if (!deleteTree(new File(FirmwareDownload.dir(context), "ranges-24B156")))
            Log.w(TAG, "Could not release all Safari setup files");
    }

    private String integrityError(Device device, String error) {
        if (error == null) return null;
        String[] causes = error.split(": ");
        for (int i = 0; i + 1 < causes.length; i++) {
            String cause = causes[i + 1];
            if (!(cause.startsWith("invalid ") && (cause.endsWith(" HMAC") || cause.contains(" checksum")))
                    && !cause.startsWith("integrity check failed")) continue;
            for (String member : device.members) {
                if (!causes[i].equals(FirmwareDownload.file(context, member).getPath())) continue;
                // fwprep labels images from a local IPSW with the same path as downloaded images.
                if (local != null) return context.getString(R.string.install_corrupt_local);
                return FirmwareDownload.deleteMember(context, member)
                        ? context.getString(R.string.install_corrupt_download) : null;
            }
        }
        return null;
    }

    // SCM_RIGHTS transfers the already-authorized descriptor without reopening its path.
    private void sendFirmwareFd(File path, ParcelFileDescriptor fd) throws IOException, InterruptedException {
        long deadline = System.nanoTime() + 15_000_000_000L;
        IOException last = null;
        while (!stopped && process.isAlive() && System.nanoTime() < deadline) {
            try (LocalSocket socket = new LocalSocket()) {
                try {
                    socket.connect(new LocalSocketAddress(path.getAbsolutePath(), LocalSocketAddress.Namespace.FILESYSTEM));
                } catch (IOException e) {
                    last = e;
                    Thread.sleep(50);
                    continue;
                }
                if (socket.getPeerCredentials().getUid() != android.os.Process.myUid())
                    throw new IOException("Unexpected firmware socket peer");
                socket.setFileDescriptorsForSend(new FileDescriptor[]{fd.getFileDescriptor()});
                socket.getOutputStream().write(1);
                socket.getOutputStream().flush();
                return;
            }
        }
        throw new IOException("Firmware descriptor handoff failed", last);
    }

    private static int indexOf(String step) {
        for (int i = 0; i < STEPS.length; i++) if (STEPS[i].equals(step)) return i;
        return -1;
    }

    /** Deletes a file or a tree, not following links; also Kernel.finishDeleting's. */
    static boolean deleteTree(File f) {
        if (f.isDirectory() && !java.nio.file.Files.isSymbolicLink(f.toPath())) {
            // A directory iOS made read-only in a root that booted: the app owns it all the same.
            if (!f.canWrite() || !f.canExecute() || !f.canRead()) {
                f.setReadable(true, true);
                f.setWritable(true, true);
                f.setExecutable(true, true);
            }
            File[] all = f.listFiles();
            if (all != null) for (File c : all) deleteTree(c);
        }
        return f.delete() || !f.exists();
    }
}
