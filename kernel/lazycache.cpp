// SPDX-License-Identifier: GPL-3.0-or-later
// lazycache — the shared cache's files a piece at a time. What and why: lazycache.h.
// Called from loader.cpp (map_cache_file, reset_and_map_shared_cache, map_shared_cache),
// signals.cpp (SIGBUS), and before ikernel's own guest-memory copies (bsd_sysctl.cpp copy_in /
// copy_out, memobj.cpp read_guest_bytes / write_guest_bytes, mig.cpp's remote read, bsd.cpp's
// futex word read). Runs in signal context: only system calls and fixed tables, no allocation.
// Status 2026-12-21: written for slice 1 of docs/lazy-cache-plan.md, tested only by the
// lazy-boot workflow on the GitHub arm runner.

#include "lazycache.h"

#include <fcntl.h>
#include <sched.h>
#include <sys/file.h>
#include <sys/mman.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/time.h>
#include <sys/xattr.h>
#include <sys/un.h>
#include <sys/syscall.h>
#include <unistd.h>

#include <atomic>
#include <cerrno>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <ctime>

#include "fileport.h"
#include "log.h"
#include "vm.h"

namespace idroid::lazycache {
namespace {

constexpr char kLazyAttr[] = "user.idroid.lazy";  // tools/fwprep/image.go lazyAttr
constexpr int kMaxFiles = 160;        // the 24B156 cache has 85 files
constexpr int kMaxRanges = 1024;      // its mappings: 3-4 per file
constexpr uint32_t kMaxPieces = 1u << 17;  // 32 GiB of cache at 256 KiB a piece

struct File {
  char path[512];
  uint64_t size;
  uint32_t first;  // index of piece 0 in g_full
  uint32_t count;
  uint64_t piece;  // bytes per piece (FILE.pieces/size, else kPiece)
};
struct Range {
  uint64_t lo, hi, file_off;
  int file;
};

File g_files[kMaxFiles];
int g_nfiles;
Range g_ranges[kMaxRanges];
std::atomic<int> g_nranges{0};
uint32_t g_npieces;
char g_dir[512];  // the lazy files' directory, where the filler listens; "" when nothing is lazy
constexpr int kFillerWait = 120;  // seconds
// Per process: the pieces this process has seen full (a full piece never empties).
std::atomic<uint8_t> g_full[kMaxPieces];
uint8_t g_order[kMaxPieces];  // FILE.pieces/orders (lazycache.h); 0 without it
std::atomic<uint32_t> g_fills{0}, g_efaults{0};
std::atomic<uint64_t> g_fill_bytes{0};

const char* base_name(const char* p) {
  const char* s = strrchr(p, '/');
  return s ? s + 1 : p;
}

// ikernel's own descriptors live at fileport::kPrivate and above (iokit_package.h, gpu.cpp, bsd.cpp);
// guest programs get the lowest free numbers from their own opens. A piece opened at a low number
// shared that range, where another guest thread's close/dup2 of the number turned this file's writes
// into another file's or into EBADF (lazy-boot run 50803897189: ".07 piece 52 ... Bad file
// descriptor", then MobileSafari SIGBUS). So: open, move above kPrivate at once (F_DUPFD_CLOEXEC, as
// ikernel does elsewhere), and check the moved descriptor is still the file named.
int open_private(const char* path, int flags) {
  for (int attempt = 0; attempt < 4; ++attempt) {
    const int low = open(path, flags | O_CLOEXEC);
    if (low < 0) return -1;
    const int fd = fcntl(low, F_DUPFD_CLOEXEC, fileport::kPrivate);
    close(low);
    if (fd < 0) return -1;
    struct stat a, b;
    if (fstat(fd, &a) == 0 && stat(path, &b) == 0 && a.st_dev == b.st_dev && a.st_ino == b.st_ino) return fd;
    logf("lazycache: fd race: %s changed under its descriptor (attempt %d)", path, attempt + 1);
    close(fd);
  }
  errno = EBADF;
  return -1;
}

int file_index(const char* host_path) {
  for (int i = 0; i < g_nfiles; ++i)
    if (strcmp(g_files[i].path, host_path) == 0) return i;
  if (g_nfiles == kMaxFiles || strlen(host_path) >= sizeof g_files[0].path) return -1;
  struct stat st;
  if (stat(host_path, &st) != 0) return -1;
  const uint64_t size = static_cast<uint64_t>(st.st_size);
  // The piece size the pieces were cut with: FILE.pieces/size (decimal bytes, a multiple of 16 KiB,
  // the cache's page), written by whoever made the file lazy; kPiece when there is none.
  uint64_t piece = kPiece;
  char sp[600], txt[32] = {0};
  snprintf(sp, sizeof sp, "%s.pieces/size", host_path);
  if (const int sfd = open_private(sp, O_RDONLY); sfd >= 0) {
    const ssize_t r = pread(sfd, txt, sizeof txt - 1, 0);
    close(sfd);
    const uint64_t v = r > 0 ? strtoull(txt, nullptr, 10) : 0;
    if (v >= 16384 && v % 16384 == 0) piece = v;
    else logf("lazycache: %s: bad piece size '%s', using %llu", sp, txt, static_cast<unsigned long long>(kPiece));
  }
  const uint64_t count = (size + piece - 1) / piece;
  if (g_npieces + count > kMaxPieces) return -1;
  File& f = g_files[g_nfiles];
  strcpy(f.path, host_path);
  if (!g_dir[0]) {
    const char* slash = strrchr(host_path, '/');
    if (slash) snprintf(g_dir, sizeof g_dir, "%.*s", static_cast<int>(slash - host_path), host_path);
  }
  f.size = size;
  f.piece = piece;
  f.first = g_npieces;
  f.count = static_cast<uint32_t>(count);
  for (uint32_t i = 0; i < f.count; ++i) g_order[f.first + i] = 0;
  snprintf(sp, sizeof sp, "%s.pieces/orders", host_path);
  if (const int ofd = open_private(sp, O_RDONLY); ofd >= 0) {
    uint8_t* o = g_order + f.first;
    bool good = pread(ofd, o, f.count, 0) == static_cast<ssize_t>(f.count);
    close(ofd);
    for (uint32_t i = 0; i < f.count && good; ++i) good = o[i] >= '0' && o[i] <= '6';
    for (uint32_t i = 0; i < f.count && good; ++i) o[i] = static_cast<uint8_t>(o[i] - '0');
    // Every piece of a merged one has its order: head() finds the same first piece from each.
    for (uint32_t i = 0; i < f.count && good; ++i) good = o[i] == o[i & ~((1u << o[i]) - 1)];
    if (!good) {
      logf("lazycache: %s is not usable", sp);
      errno = EINVAL;
      return -1;
    }
  }
  g_npieces += f.count;
  return g_nfiles++;
}

void piece_path(const File& f, uint64_t n, char* out, size_t cap) {
  snprintf(out, cap, "%s.pieces/%llu", f.path, static_cast<unsigned long long>(n));
}

// The first piece of the merged one that piece n is part of, and its bytes (n itself and f.piece where none are merged).
uint64_t head(const File& f, uint64_t n) { return n & ~((uint64_t{1} << g_order[f.first + n]) - 1); }
uint64_t span(const File& f, uint64_t h) { return f.piece << g_order[f.first + h]; }

uint64_t piece_len(const File& f, uint64_t h) {
  const uint64_t lo = h * f.piece;
  return f.size - lo < span(f, h) ? f.size - lo : span(f, h);
}

// Copies [from, from + len) of src to [to, ...) of dst: copy_file_range, else read and write.
bool copy_bytes(int src, uint64_t from, int dst, uint64_t to, uint64_t len) {
  loff_t in = static_cast<loff_t>(from), out = static_cast<loff_t>(to);
  while (len) {
    // The raw call: bionic declares copy_file_range only from API 34; the APK targets 33.
    const ssize_t c = syscall(SYS_copy_file_range, src, &in, dst, &out, static_cast<size_t>(len), 0u);
    if (c < 0 && errno == EINTR) continue;
    if (c <= 0) break;
    len -= static_cast<uint64_t>(c);
  }
  if (!len) return true;
  constexpr size_t kBuf = 64 << 10;
  void* buf = mmap(nullptr, kBuf, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
  if (buf == MAP_FAILED) return false;
  bool ok = true;
  while (len && ok) {
    const size_t want = len < kBuf ? static_cast<size_t>(len) : kBuf;
    const ssize_t r = pread(src, buf, want, in);
    if (r < 0 && errno == EINTR) continue;
    if (r <= 0) { ok = false; break; }
    for (ssize_t done = 0; done < r;) {
      const ssize_t w = pwrite(dst, static_cast<char*>(buf) + done, static_cast<size_t>(r - done), out + done);
      if (w < 0 && errno == EINTR) continue;
      if (w <= 0) { ok = false; break; }
      done += w;
    }
    in += r;
    out += r;
    len -= static_cast<uint64_t>(r);
  }
  munmap(buf, kBuf);
  return ok;
}

// A connection to the filler, above the guest's descriptors; -1 when there is none (logged). The address of a socket holds
// 107 characters, and an app's files directory plus the cache's is more: the directory's descriptor in /proc stands for it.
// A filler that is starting, or being started again, is waited for.
int filler_connect() {
  if (!g_dir[0]) return -1;
  const int dir = open_private(g_dir, O_PATH | O_DIRECTORY);
  if (dir < 0) return -1;
  sockaddr_un sa{};
  sa.sun_family = AF_UNIX;
  snprintf(sa.sun_path, sizeof sa.sun_path, "/proc/self/fd/%d/lazyfill.sock", dir);
  int s = -1;
  for (int tries = 0;; ++tries) {
    const int low = socket(AF_UNIX, SOCK_STREAM | SOCK_CLOEXEC, 0);
    if (low < 0) break;
    s = fcntl(low, F_DUPFD_CLOEXEC, fileport::kPrivate);  // above the guest's numbers (open_private)
    close(low);
    if (s < 0) break;
    if (connect(s, reinterpret_cast<sockaddr*>(&sa), sizeof sa) == 0) break;
    const int err = errno;
    close(s);
    s = -1;
    if ((err != ENOENT && err != ECONNREFUSED && err != EAGAIN && err != EINTR) || tries == kFillerWait * 10) {
      logf("lazycache: filler %s/lazyfill.sock: %s", g_dir, strerror(err));
      break;
    }
    if (tries == 0) logf("lazycache: waiting for the filler (%s)", strerror(err));
    timespec pause{0, 100 * 1000 * 1000};
    nanosleep(&pause, nullptr);
  }
  close(dir);
  if (s >= 0) {
    timeval tv{180, 0};  // one piece from Apple's CDN; a phone's network can stall
    setsockopt(s, SOL_SOCKET, SO_RCVTIMEO, &tv, sizeof tv);
  }
  return s;
}

// Sends one request to the filler (tools/fwprep/filler.go: "fill <name> <off> <len>\n" or "file <volume> <inode>\n") and
// writes the bytes of its answer ("ok <len>\n" and the bytes, or "err <why>\n") to dst at `to`. Only system calls and an
// anonymous mapping: this runs in signal context.
bool fetch_from_filler(const char* request, uint64_t len, int dst, uint64_t to) {
  const int s = filler_connect();
  if (s < 0) return false;
  bool ok = false;
  char line[640];
  constexpr size_t kBuf = 1 << 20;
  const size_t cap = len < kBuf ? static_cast<size_t>(len) : kBuf;
  void* buf = MAP_FAILED;
  do {
    const size_t n = strlen(request);
    if (write(s, request, n) != static_cast<ssize_t>(n)) break;
    size_t got = 0;  // the answer's first line, a byte at a time
    while (got + 1 < sizeof line) {
      const ssize_t r = ::read(s, line + got, 1);
      if (r < 0 && errno == EINTR) continue;
      if (r <= 0) break;
      if (line[got++] == '\n') break;
    }
    line[got] = 0;
    if (strncmp(line, "ok ", 3) != 0 || strtoull(line + 3, nullptr, 10) != len) {
      logf("lazycache: filler answered %.*s: %s", static_cast<int>(n - 1), request, got ? line : "(nothing)");
      break;
    }
    buf = mmap(nullptr, cap, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
    if (buf == MAP_FAILED) break;
    uint64_t have = 0;
    bool wrote = true;
    while (have < len && wrote) {
      const size_t want = len - have < cap ? static_cast<size_t>(len - have) : cap;
      const ssize_t r = ::read(s, buf, want);
      if (r < 0 && errno == EINTR) continue;
      if (r <= 0) break;
      for (ssize_t done = 0; done < r && wrote;) {
        const ssize_t w = pwrite(dst, static_cast<char*>(buf) + done, static_cast<size_t>(r - done),
                                 static_cast<off_t>(to + have + static_cast<uint64_t>(done)));
        if (w < 0 && errno == EINTR) continue;
        if (w <= 0) {
          logf("lazycache: writing %.*s: %s", static_cast<int>(n - 1), request, strerror(errno));
          wrote = false;
        } else {
          done += w;
        }
      }
      if (wrote) have += static_cast<uint64_t>(r);
    }
    if (have != len) {
      logf("lazycache: %llu of %llu bytes for %.*s", static_cast<unsigned long long>(have),
           static_cast<unsigned long long>(len), static_cast<int>(n - 1), request);
      break;
    }
    ok = true;
  } while (false);
  if (buf != MAP_FAILED) munmap(buf, cap);
  close(s);
  return ok;
}

// 1: filled now; 0: it was already full; -1: cannot be filled (logged).
int fill(int fi, uint64_t n, uint64_t pc) {
  const File& f = g_files[fi];
  if (n >= f.count) return -1;
  n = head(f, n);
  const uint32_t gp = f.first + static_cast<uint32_t>(n);
  if (g_full[gp].load(std::memory_order_acquire)) return 0;
  char pp[600];
  piece_path(f, n, pp, sizeof pp);
  const int fd = open_private(pp, O_RDWR);
  if (fd < 0) {
    logf("lazycache: cannot open %s: %s", pp, strerror(errno));
    return -1;
  }
  // One filler per piece across every process; the others wait here, then find it full.
  while (flock(fd, LOCK_EX) != 0 && errno == EINTR) {
  }
  const uint64_t want = piece_len(f, n);
  int rc = -1;
  struct stat st;
  if (fstat(fd, &st) == 0) {
    const uint64_t have = static_cast<uint64_t>(st.st_size);
    if (have >= want) {
      rc = 0;
    } else {
      // Slice 1: the bytes come from the whole copy beside the file. A piece a crashed filler
      // left part-written goes on from where it stopped: what it has is the file's.
      char src[600];
      snprintf(src, sizeof src, "%s.full", f.path);
      const int sfd = open_private(src, O_RDONLY);
      if (sfd < 0 && errno == ENOENT) {
        // Slice 3: no whole copy; the filler prepares the piece from Apple's IPSW.
        char request[640];
        snprintf(request, sizeof request, "fill %s %llu %llu\n", base_name(f.path),
                 static_cast<unsigned long long>(n * f.piece + have), static_cast<unsigned long long>(want - have));
        if (fetch_from_filler(request, want - have, fd, have)) rc = 1;
        else logf("lazycache: no source for %s piece %llu (no %s, filler failed)", base_name(f.path),
                  static_cast<unsigned long long>(n), src);
      } else if (sfd < 0) {
        logf("lazycache: no source for %s piece %llu: %s: %s", base_name(f.path),
             static_cast<unsigned long long>(n), src, strerror(errno));
      } else {
        if (copy_bytes(sfd, n * f.piece + have, fd, have, want - have)) {
          rc = 1;
        } else {
          logf("lazycache: copying %s piece %llu failed: %s", base_name(f.path),
               static_cast<unsigned long long>(n), strerror(errno));
        }
        close(sfd);
      }
    }
  }
  flock(fd, LOCK_UN);
  close(fd);
  if (rc >= 0) g_full[gp].store(1, std::memory_order_release);
  if (rc == 1) {
    const uint32_t k = g_fills.fetch_add(1, std::memory_order_relaxed) + 1;
    const uint64_t b = g_fill_bytes.fetch_add(want, std::memory_order_relaxed) + want;
    logf("lazycache: fill %s piece %llu (%llu bytes) pc %#llx; this process filled %u pieces, %llu KiB",
         base_name(f.path), static_cast<unsigned long long>(n), static_cast<unsigned long long>(want),
         static_cast<unsigned long long>(pc), k, static_cast<unsigned long long>(b >> 10));
  }
  return rc;
}

int find_range(uint64_t addr) {
  const int nr = g_nranges.load(std::memory_order_acquire);
  for (int i = 0; i < nr; ++i)
    if (addr >= g_ranges[i].lo && addr < g_ranges[i].hi) return i;
  return -1;
}

}  // namespace

void reset() {
  g_nranges.store(0, std::memory_order_release);
  g_nfiles = 0;
  g_npieces = 0;
  for (auto& b : g_full) b.store(0, std::memory_order_relaxed);
}

bool is_lazy(const char* host_path) {
  char p[600];
  snprintf(p, sizeof p, "%s.pieces", host_path);
  struct stat st;
  return stat(p, &st) == 0 && S_ISDIR(st.st_mode);
}

ssize_t read(const char* host_path, void* buf, size_t n, uint64_t off) {
  const int fi = file_index(host_path);
  if (fi < 0) {
    errno = ENOSPC;
    return -1;
  }
  const File& f = g_files[fi];
  size_t done = 0;
  while (done < n && off + done < f.size) {
    const uint64_t at = off + done, p = head(f, at / f.piece), in = at - p * f.piece;
    if (fill(fi, p, 0) < 0) {
      errno = EIO;
      return -1;
    }
    char pp[600];
    piece_path(f, p, pp, sizeof pp);
    const int fd = open_private(pp, O_RDONLY);
    if (fd < 0) return -1;
    size_t want = n - done;
    if (want > span(f, p) - in) want = static_cast<size_t>(span(f, p) - in);
    const ssize_t r = pread(fd, static_cast<char*>(buf) + done, want, static_cast<off_t>(in));
    close(fd);
    if (r <= 0) return done ? static_cast<ssize_t>(done) : r;
    done += static_cast<size_t>(r);
  }
  return static_cast<ssize_t>(done);
}

bool map(const char* host_path, uint64_t addr, uint64_t size, uint64_t file_off, int prot) {
  const int fi = file_index(host_path);
  if (fi < 0) {
    errno = ENOSPC;
    return false;
  }
  const File& f = g_files[fi];
  for (uint64_t at = 0; at < size;) {
    const uint64_t off = file_off + at;
    if (off / f.piece >= f.count) {
      errno = EINVAL;
      return false;
    }
    const uint64_t p = head(f, off / f.piece), in = off - p * f.piece;
    uint64_t len = size - at;
    if (len > span(f, p) - in) len = span(f, p) - in;
    char pp[600];
    piece_path(f, p, pp, sizeof pp);
    const int fd = open_private(pp, O_RDONLY);
    if (fd < 0) return false;
    void* r = mmap(reinterpret_cast<void*>(addr + at), len, prot, MAP_PRIVATE | MAP_FIXED, fd,
                   static_cast<off_t>(in));
    const int err = errno;
    close(fd);
    if (r == MAP_FAILED) {
      errno = err;
      return false;
    }
    at += len;
  }
  const int nr = g_nranges.load(std::memory_order_relaxed);
  for (int i = 0; i < nr; ++i)
    if (g_ranges[i].lo == addr && g_ranges[i].hi == addr + size && g_ranges[i].file == fi) return true;
  if (nr == kMaxRanges) {
    logf("lazycache: more than %d lazy mappings: %s @%#llx is not served", kMaxRanges, base_name(host_path),
         static_cast<unsigned long long>(addr));
    return true;
  }
  g_ranges[nr] = {addr, addr + size, file_off, fi};
  g_nranges.store(nr + 1, std::memory_order_release);
  return true;
}

// Whether this thread has now faulted at addr more than 3 times in a row. A fault on something that is there already is
// another thread's work seen late, once or twice; one that keeps coming back is not ours to serve. Counted per thread: many
// threads can wait for one piece at one address, and each of them comes here once (cloudd and trustd were ended by a count
// they shared). (Plain atomics, not thread_local: in guest code TPIDR_EL0 is ikernel's, not libc's.) Two threads on one slot
// only restart each other's count.
static bool fault_repeats(uint64_t addr) {
  struct Again {
    std::atomic<int> tid{0};
    std::atomic<uint64_t> addr{0};
    std::atomic<int> n{0};
  };
  static Again again[256];
  const int tid = static_cast<int>(syscall(SYS_gettid));
  Again& a = again[static_cast<unsigned>(tid) % 256];
  const bool same = a.tid.exchange(tid, std::memory_order_relaxed) == tid;
  const int k = (a.addr.exchange(addr, std::memory_order_relaxed) == addr && same)
                    ? a.n.fetch_add(1, std::memory_order_relaxed) + 1
                    : (a.n.store(0, std::memory_order_relaxed), 0);
  return k >= 3;
}

bool on_fault(uint64_t addr, uint64_t pc) {
  const int r = find_range(addr);
  if (r < 0) return false;
  const Range& rg = g_ranges[r];
  const uint64_t n = (rg.file_off + (addr - rg.lo)) / g_files[rg.file].piece;
  const int rc = fill(rg.file, n, pc);
  if (rc == 1) return true;
  if (rc < 0) return false;
  // Full already: another thread filled it after this one faulted. Go again, unless it keeps coming back (past the cache
  // file's own end).
  if (!fault_repeats(addr)) return true;
  logf("lazycache: SIGBUS at %#llx (pc %#llx) in %s piece %llu, which is full", static_cast<unsigned long long>(addr),
       static_cast<unsigned long long>(pc), base_name(g_files[rg.file].path), static_cast<unsigned long long>(n));
  return false;
}

// ---- holed files (lazycache.h) ----

namespace {

constexpr char kHaveAttr[] = "user.idroid.have";  // a bit for each kHole bytes that are there
constexpr uint64_t kHole = 128 << 10;
constexpr int kMaxHoles = 8, kMaxHoleMaps = 64;
constexpr uint64_t kMaxHoleBits = 4096;  // files of up to 512 MiB

struct Hole {
  char path[512];
  char mark[40];  // "<volume> <inode>"
  uint64_t size;
  dev_t dev;
  ino_t ino;
  std::atomic<uint8_t> have[kMaxHoleBits / 8];  // what this process has seen there
};
struct HoleMap {
  uint64_t lo, hi, off;
  int hole;
};
Hole g_holes[kMaxHoles];
int g_nholes;
HoleMap g_hole_maps[kMaxHoleMaps];
std::atomic<int> g_nhole_maps{0};
// Guards g_hole_maps. Never held across a fetch, a fault or a wait.
std::atomic_flag g_hole_lock = ATOMIC_FLAG_INIT;
struct HoleGuard {
  HoleGuard() { while (g_hole_lock.test_and_set(std::memory_order_acquire)) sched_yield(); }
  ~HoleGuard() { g_hole_lock.clear(std::memory_order_release); }
};

bool hole_has(const Hole& h, uint64_t n) { return h.have[n / 8].load(std::memory_order_acquire) >> (n % 8) & 1; }

// Reads the file's bits into this process's. The attribute only ever gains bits.
void hole_refresh(Hole& h, int fd) {
  uint8_t bits[kMaxHoleBits / 8];
  const ssize_t n = fd >= 0 ? fgetxattr(fd, kHaveAttr, bits, sizeof bits) : getxattr(h.path, kHaveAttr, bits, sizeof bits);
  for (ssize_t i = 0; i < n; ++i)
    if (bits[i]) h.have[i].fetch_or(bits[i], std::memory_order_acq_rel);
}

bool hole_fill(Hole& h, uint64_t n) {
  if (hole_has(h, n)) return true;
  const int fd = open_private(h.path, O_RDWR);
  if (fd < 0) {
    logf("lazycache: cannot open %s: %s", h.path, strerror(errno));
    return false;
  }
  while (flock(fd, LOCK_EX) != 0 && errno == EINTR) {
  }
  hole_refresh(h, fd);  // another process may have fetched it meanwhile
  bool ok = hole_has(h, n);
  if (!ok) {
    struct stat st;
    const bool dated = fstat(fd, &st) == 0;
    const uint64_t at = n * kHole, len = h.size - at < kHole ? h.size - at : kHole;
    char request[128];
    snprintf(request, sizeof request, "part %s %llu %llu\n", h.mark, static_cast<unsigned long long>(at),
             static_cast<unsigned long long>(len));
    ok = fetch_from_filler(request, len, fd, at);
    if (ok) {
      if (dated) {
        const timespec times[2] = {st.st_atim, st.st_mtim};
        futimens(fd, times);
      }
      // On disk before the bit is: a phone that dies in between must not take a hole for the file's bytes.
      uint8_t bits[kMaxHoleBits / 8] = {};
      const ssize_t had = fgetxattr(fd, kHaveAttr, bits, sizeof bits);
      bits[n / 8] = static_cast<uint8_t>(bits[n / 8] | 1u << (n % 8));
      const size_t want = static_cast<size_t>((h.size + kHole - 1) / kHole + 7) / 8;
      ok = fdatasync(fd) == 0 && had <= static_cast<ssize_t>(want) && fsetxattr(fd, kHaveAttr, bits, want, 0) == 0;
      if (ok) h.have[n / 8].fetch_or(static_cast<uint8_t>(1u << (n % 8)), std::memory_order_acq_rel);
    }
    logf("lazycache: part %s %llu%s", base_name(h.path), static_cast<unsigned long long>(n), ok ? "" : ": NOT fetched");
  }
  flock(fd, LOCK_UN);
  close(fd);
  return ok;
}

bool hole_fill_range(Hole& h, uint64_t off, uint64_t len) {
  if (off >= h.size || !len) return true;
  const uint64_t end = len > h.size - off ? h.size : off + len;
  bool ok = true;
  for (uint64_t n = off / kHole; n <= (end - 1) / kHole; ++n) ok = hole_fill(h, n) && ok;
  return ok;
}

Hole* hole_of(int fd) {
  struct stat st;
  if (!g_nholes || fd < 0 || fstat(fd, &st) != 0 || !S_ISREG(st.st_mode)) return nullptr;
  for (int i = 0; i < g_nholes; ++i)
    if (g_holes[i].ino == st.st_ino && g_holes[i].dev == st.st_dev) return &g_holes[i];
  return nullptr;
}

// Fetches and opens up the part of map m that chunk n of its file is. m is a copy: the map may be gone by now, so what is
// opened is checked against the table under the lock.
bool hole_open(const HoleMap& m, uint64_t n) {
  if (!hole_fill(g_holes[m.hole], n)) return false;
  HoleGuard guard;
  const int count = g_nhole_maps.load(std::memory_order_acquire);
  for (int i = 0; i < count; ++i) {
    const HoleMap& now = g_hole_maps[i];
    if (now.hole != m.hole || now.lo - now.off != m.lo - m.off) continue;
    const uint64_t from = n * kHole, to = from + kHole, end = now.off + (now.hi - now.lo);
    const uint64_t a = from > now.off ? from : now.off, b = to < end ? to : end;
    if (a < b) mprotect(reinterpret_cast<void*>(now.lo + (a - now.off)), b - a, PROT_READ);
  }
  return true;
}

bool hole_map_at(uint64_t addr, uint64_t len, int from, HoleMap* out, int* next) {
  HoleGuard guard;
  const int count = g_nhole_maps.load(std::memory_order_acquire);
  for (int i = from; i < count; ++i) {
    if (addr >= g_hole_maps[i].hi || addr + len <= g_hole_maps[i].lo) continue;
    *out = g_hole_maps[i];
    *next = i + 1;
    return true;
  }
  return false;
}

void prefill_holes(uint64_t addr, uint64_t len) {
  if (!g_nhole_maps.load(std::memory_order_acquire) || !len || addr + len < addr) return;
  HoleMap m;
  for (int i = 0; hole_map_at(addr, len, i, &m, &i);) {
    const uint64_t a = addr > m.lo ? addr : m.lo, b = addr + len < m.hi ? addr + len : m.hi;
    const uint64_t last = m.off + (b - 1 - m.lo);
    for (uint64_t n = (m.off + (a - m.lo)) / kHole; n <= last / kHole && n * kHole < g_holes[m.hole].size; ++n) hole_open(m, n);
  }
}

}  // namespace

void load_holes(const char* list_host_path, const char* root) {
  if (g_nholes) return;
  const int fd = open_private(list_host_path, O_RDONLY);
  if (fd < 0) return;
  static char text[4096];
  const ssize_t got = pread(fd, text, sizeof text - 1, 0);
  close(fd);
  text[got > 0 ? got : 0] = 0;
  for (char* line = text; *line && g_nholes < kMaxHoles;) {
    char* end = strchr(line, '\n');
    if (!end) break;  // a line is whole
    *end = 0;
    Hole& h = g_holes[g_nholes];
    char vol[8];
    unsigned long long inode = 0, size = 0;
    int at = 0;
    struct stat st;
    if (sscanf(line, "%7s %llu %llu %n", vol, &inode, &size, &at) == 3 && at && size && size <= kMaxHoleBits * kHole &&
        snprintf(h.path, sizeof h.path, "%s/%s", root, line + at) < static_cast<int>(sizeof h.path) &&
        stat(h.path, &st) == 0 && static_cast<uint64_t>(st.st_size) == size) {
      snprintf(h.mark, sizeof h.mark, "%s %llu", vol, inode);
      h.size = size;
      h.dev = st.st_dev;
      h.ino = st.st_ino;
      hole_refresh(h, -1);
      ++g_nholes;
    } else {
      logf("lazycache: holes: cannot use \"%s\"", line);
    }
    line = end + 1;
  }
}

bool before_read(int fd, int64_t off, uint64_t len) {
  if (!g_nholes) return true;
  Hole* h = hole_of(fd);
  if (!h) return true;
  if (off < 0) off = lseek(fd, 0, SEEK_CUR);
  return off < 0 || hole_fill_range(*h, static_cast<uint64_t>(off), len);
}

bool mapped(int fd, uint64_t addr, uint64_t len, uint64_t off, int prot) {
  if (!g_nholes) return true;
  Hole* h = hole_of(fd);
  if (!h) return true;
  hole_refresh(*h, -1);
  const uint64_t in_file = off < h->size ? (len < h->size - off ? len : h->size - off) : 0;
  if (!in_file) return true;
  bool lazy = prot == PROT_READ;
  if (lazy) {
    HoleGuard guard;
    const int n = g_nhole_maps.load(std::memory_order_acquire);
    if (n == kMaxHoleMaps) {
      lazy = false;
    } else {
      g_hole_maps[n] = {addr, addr + vm::round_up(in_file), off, static_cast<int>(h - g_holes)};
      g_nhole_maps.store(n + 1, std::memory_order_release);
      for (uint64_t k = off / kHole; k <= (off + in_file - 1) / kHole; ++k) {
        if (hole_has(*h, k)) continue;
        const uint64_t from = k * kHole > off ? k * kHole : off;
        const uint64_t to = (k + 1) * kHole < off + in_file ? (k + 1) * kHole : off + vm::round_up(in_file);
        mprotect(reinterpret_cast<void*>(addr + (from - off)), to - from, PROT_NONE);
      }
    }
  }
  return lazy || hole_fill_range(*h, off, in_file);
}

bool on_hole_fault(uint64_t addr) {
  if (!g_nhole_maps.load(std::memory_order_acquire)) return false;
  HoleMap m;
  int next;
  if (!hole_map_at(addr, 1, 0, &m, &next)) return false;
  // Opened already: another thread did it after this one faulted, or the access is not allowed (a write).
  return !fault_repeats(addr) && hole_open(m, (m.off + (addr - m.lo)) / kHole);
}

void open_holes(uint64_t addr, uint64_t len) { prefill_holes(addr, len); }

void forget_all() {
  g_hole_lock.clear(std::memory_order_release);  // one thread now: a lock another held at fork is no one's
  g_nhole_maps.store(0, std::memory_order_release);
}

void forget(uint64_t addr, uint64_t len) {
  if (!g_nhole_maps.load(std::memory_order_acquire) || !len) return;
  HoleGuard guard;
  const uint64_t end = addr + len < addr ? ~0ull : addr + len;
  int n = g_nhole_maps.load(std::memory_order_acquire);
  for (int i = 0; i < n;) {
    HoleMap& m = g_hole_maps[i];
    if (end <= m.lo || addr >= m.hi) {
      ++i;
      continue;
    }
    const HoleMap was = m;
    const bool left = addr > was.lo, right = end < was.hi;
    if (left) m.hi = addr;
    if (right) {
      const HoleMap rest = {end, was.hi, was.off + (end - was.lo), was.hole};
      if (!left) {
        m = rest;
      } else if (n < kMaxHoleMaps) {
        g_hole_maps[n++] = rest;
      } else {
        // 64 maps of holed files, and one of them cut in the middle: what is closed in the rest stays closed (a fault, not zeros).
        logf("lazycache: no room for the rest of a holed map at %#llx", static_cast<unsigned long long>(end));
      }
    }
    if (!left && !right) {
      m = g_hole_maps[--n];
      continue;
    }
    ++i;
  }
  g_nhole_maps.store(n, std::memory_order_release);
}

bool whole(const char* host_path) {
  for (int i = 0; i < g_nholes; ++i)
    if (strcmp(g_holes[i].path, host_path) == 0) return hole_fill_range(g_holes[i], 0, g_holes[i].size);
  return true;
}

void prefill(uint64_t addr, uint64_t len) {
  prefill_holes(addr, len);
  const int nr = g_nranges.load(std::memory_order_acquire);
  if (!nr || !len) return;
  const uint64_t end = addr + len < addr ? ~0ull : addr + len;
  for (int i = 0; i < nr; ++i) {
    const Range& rg = g_ranges[i];
    if (end <= rg.lo || addr >= rg.hi) continue;
    const uint64_t lo = addr > rg.lo ? addr : rg.lo, hi = end < rg.hi ? end : rg.hi;
    const uint64_t p0 = (rg.file_off + (lo - rg.lo)) / g_files[rg.file].piece, p1 = (rg.file_off + (hi - 1 - rg.lo)) / g_files[rg.file].piece;
    for (uint64_t p = p0; p <= p1; ++p) fill(rg.file, p, 0);
  }
}

bool filled(uint64_t addr, uint64_t len) {
  const int nr = g_nranges.load(std::memory_order_acquire);
  if (!nr || !len) return true;
  const uint64_t end = addr + len < addr ? ~0ull : addr + len;
  for (int i = 0; i < nr; ++i) {
    const Range& rg = g_ranges[i];
    if (end <= rg.lo || addr >= rg.hi) continue;
    const File& f = g_files[rg.file];
    const uint64_t lo = addr > rg.lo ? addr : rg.lo, hi = end < rg.hi ? end : rg.hi;
    const uint64_t last = (rg.file_off + (hi - 1 - rg.lo)) / f.piece;
    for (uint64_t p = head(f, (rg.file_off + (lo - rg.lo)) / f.piece); p <= last; p += span(f, p) / f.piece) {
      if (g_full[f.first + p].load(std::memory_order_acquire)) continue;
      char pp[600];
      struct stat st;
      piece_path(f, p, pp, sizeof pp);
      if (stat(pp, &st) != 0 || static_cast<uint64_t>(st.st_size) < piece_len(f, p)) return false;
    }
  }
  return true;
}

bool file(const char* host_path, bool run) {
  if (!g_dir[0]) return true;
  char mark[64];
  ssize_t n = getxattr(host_path, kLazyAttr, mark, sizeof mark - 1);
  if (n <= 0) return true;
  if (mark[0] == 'x' && !run) return true;
  const int fd = open_private(host_path, O_RDWR);
  if (fd < 0) {
    logf("lazycache: cannot open %s: %s", host_path, strerror(errno));
    return false;
  }
  while (flock(fd, LOCK_EX) != 0 && errno == EINTR) {
  }
  bool ok = true;
  struct stat st;
  n = fgetxattr(fd, kLazyAttr, mark, sizeof mark - 1);  // still, or did another process fetch it meanwhile?
  if (n > 0 && fstat(fd, &st) == 0) {
    mark[n] = 0;
    char request[96];
    snprintf(request, sizeof request, "file %s\n", mark[0] == 'x' ? mark + 2 : mark);
    ok = fetch_from_filler(request, static_cast<uint64_t>(st.st_size), fd, 0);
    if (ok) {
      const timespec times[2] = {st.st_atim, st.st_mtim};  // iOS compares some files' dates with what it noted of them
      futimens(fd, times);
      ok = fremovexattr(fd, kLazyAttr) == 0;
    }
    logf("lazycache: file %s (%lld bytes, %s)%s", host_path, static_cast<long long>(st.st_size), run ? "run" : "opened",
         ok ? "" : ": NOT fetched");
  }
  flock(fd, LOCK_UN);
  close(fd);
  return ok;
}

void file_replaced(const char* host_path) {
  if (g_dir[0]) removexattr(host_path, kLazyAttr);
}

void note_efault() {
  if (!g_nranges.load(std::memory_order_relaxed)) return;
  const uint32_t c = g_efaults.fetch_add(1, std::memory_order_relaxed) + 1;
  if (c <= 64 || (c & (c - 1)) == 0) logf("lazycache: a host system call failed with EFAULT (%u so far)", c);
}

}  // namespace idroid::lazycache
