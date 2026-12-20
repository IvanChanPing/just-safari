// SPDX-License-Identifier: GPL-3.0-or-later
// One boot-wide decoder owns the seek tables. All tasks inherit a sparse
// memfd and map it privately so CPU patches and guest writes stay local.
#include "fileport.h"
#include "loader.h"
#include "log.h"
#include "memobj.h"

#include <signal.h>
#include <asm/sigcontext.h>
#include <fcntl.h>
#include <linux/futex.h>
#include <pthread.h>
#include <sys/mman.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <unistd.h>
#include <zstd_seekable.h>

#include <algorithm>
#include <atomic>
#include <cerrno>
#include <climits>
#include <cstring>
#include <string>

namespace idroid::loader {
namespace {
constexpr size_t kFrame = 256 * 1024;
// The 24B156 inventory has 81 subcaches, 106 regions and under 24K frames.
// Bound all metadata before the first fork and reject larger layouts.
constexpr unsigned kFiles = 128, kRegions = 256, kFrames = 32768;
constexpr timespec kTimeout{30, 0};  // Detect a lost parent during local IO.
enum : unsigned { kCold, kRequested, kReady, kError };
struct Requests {
  unsigned generation;
  unsigned pending[kFrames / 32];
  unsigned state[kFrames];
};
struct Archive {
  std::string path;
  ZSTD_seekable* reader;
  unsigned first, count;
  size_t bytes;
};
struct Region {
  uint64_t base, length, offset;
  int prot;
  bool mutable_data;
  unsigned slot;
};
Archive archives[kFiles];
Region regions[kRegions];
unsigned files, ranges, frames, slots;
// Per-process state, copied on fork. Never restore the original permissions
// over a later guest protection change. Count split frames separately.
unsigned exposed[kFrames + kRegions];
unsigned char owner[kFrames];
Requests* shared;
int backing = -1;
unsigned char* output;
bool started;

void wake(unsigned* word) {
  syscall(SYS_futex, word, FUTEX_WAKE, INT_MAX, nullptr, nullptr, 0);
}

// A checksum or extent mismatch poisons the frame for every waiter. The
// workflow reconciles global frame numbers across all forked consumers.
void fill(unsigned i) {
  auto& a = archives[owner[i]];
  unsigned local = i - a.first;
  auto* dst = output + i * kFrame;
  size_t n = ZSTD_seekable_decompressFrame(a.reader, dst, kFrame, local);
  bool ok = !ZSTD_isError(n) && n && n == ZSTD_seekable_getFrameDecompressedSize(a.reader, local);
  if (ok) __builtin___clear_cache(reinterpret_cast<char*>(dst), reinterpret_cast<char*>(dst + n));
  // Per-frame accounting belongs to the ARM64 workflow. Keep Android
  // logs bounded while retaining all decoder failures.
#ifdef __ANDROID__
  if (!ok) logf("safari-pager error frame=%u", i);
#else
  logf("safari-pager %s frame=%u bytes=%zu", ok ? "ready" : "error", i, n);
#endif
  __atomic_store_n(&shared->state[i], ok ? kReady : kError, __ATOMIC_RELEASE);
  wake(&shared->state[i]);
}

// Read generation before the scan so a concurrent request invalidates
// FUTEX_WAIT. Only this worker enters Zstandard once registration ends.
void* decode(void*) {
  for (;;) {
    unsigned before = __atomic_load_n(&shared->generation, __ATOMIC_ACQUIRE);
    for (unsigned j = 0; j < (frames + 31) / 32; ++j) {
      auto* pending = &shared->pending[j];
      if (!__atomic_load_n(pending, __ATOMIC_ACQUIRE)) continue;
      unsigned bits = __atomic_exchange_n(pending, 0, __ATOMIC_ACQ_REL);
      for (; bits; bits &= bits - 1) fill(j * 32 + __builtin_ctz(bits));
    }
    syscall(SYS_futex, &shared->generation, FUTEX_WAIT, before, nullptr, nullptr, 0);
  }
}

// Deduplicate page requests across processes without an inherited mutex.
// No allocation, file access or decompression on the faulting thread.
bool fetch(unsigned i) {
  auto* state = &shared->state[i];
  unsigned expected = kCold;
  if (__atomic_compare_exchange_n(state, &expected, kRequested, false, __ATOMIC_ACQ_REL, __ATOMIC_ACQUIRE)) {
    __atomic_fetch_or(&shared->pending[i / 32], 1u << (i % 32), __ATOMIC_RELEASE);
    __atomic_add_fetch(&shared->generation, 1, __ATOMIC_RELEASE);
    wake(&shared->generation);
  }
  while (__atomic_load_n(state, __ATOMIC_ACQUIRE) == kRequested) {
    if (syscall(SYS_futex, state, FUTEX_WAIT, kRequested, &kTimeout, nullptr, 0) < 0 &&
        errno != EINTR && errno != EAGAIN) {
      logf("safari-pager error frame=%u wait errno=%d", i, errno);
      return false;
    }
  }
  unsigned final_state = __atomic_load_n(state, __ATOMIC_ACQUIRE);
  if (final_state != kReady) logf("safari-pager error frame=%u state=%u", i, final_state);
  return final_state == kReady;
}

// File-backed compressed bytes are reclaimable. Close each source descriptor
// immediately. The boot process keeps its read-only view for the reader.
Archive& archive(const char* path) {
  for (unsigned i = 0; i < files; ++i)
    if (archives[i].path == path) return archives[i];
  if (started || files == kFiles) fatal("safari-pager error unexpected archive");
  if (backing < 0) {
    // Guest spawn closes low descriptors before reset_and_map_shared_cache.
    // Keep the backing in the same private range as process images. The
    // five-site check exercises writable remaps in every child process.
    int raw = syscall(SYS_memfd_create, "safari-cache", 1);
    if (raw < 0) fatal("safari-pager error creating backing: %s", strerror(errno));
    backing = fcntl(raw, F_DUPFD_CLOEXEC, fileport::kPrivate);
    if (backing < 0) fatal("safari-pager error reserving descriptor: %s", strerror(errno));
    close(raw);
    if (ftruncate(backing, kFrames * kFrame)) fatal("safari-pager error backing: %s", strerror(errno));
    output = static_cast<unsigned char*>(mmap(nullptr, kFrames * kFrame, PROT_READ | PROT_WRITE,
                                              MAP_SHARED, backing, 0));
    shared = static_cast<Requests*>(mmap(nullptr, sizeof(Requests), PROT_READ | PROT_WRITE,
                                        MAP_SHARED | MAP_ANONYMOUS, -1, 0));
    if (output == MAP_FAILED || shared == MAP_FAILED) fatal("safari-pager error shared memory");
  }
  auto& a = archives[files];
  a.path = path;
  int fd = open((a.path + ".map").c_str(), O_RDONLY | O_CLOEXEC | O_NOFOLLOW);
  struct stat st{};
  if (fd < 0 || fstat(fd, &st) || !S_ISREG(st.st_mode) || st.st_size <= 0)
    fatal("safari-pager error opening %s", path);
  void* src = mmap(nullptr, st.st_size, PROT_READ, MAP_PRIVATE, fd, 0);
  close(fd);
  a.reader = ZSTD_seekable_create();
  if (src == MAP_FAILED || !a.reader || ZSTD_isError(ZSTD_seekable_initBuff(a.reader, src, st.st_size)))
    fatal("safari-pager error seek table %s", path);
  a.first = frames;
  a.count = ZSTD_seekable_getNumFrames(a.reader);
  if (!a.count || a.count > kFrames - frames) fatal("safari-pager error frame count");
  for (unsigned i = 0; i < a.count; ++i) {
    size_t n = ZSTD_seekable_getFrameDecompressedSize(a.reader, i);
    if (n > kFrame || (i + 1 < a.count && n != kFrame) ||
        ZSTD_seekable_getFrameDecompressedOffset(a.reader, i) != a.bytes)
      fatal("safari-pager error frame layout");
    a.bytes += n;
    owner[frames++] = files;
  }
  ++files;
  return a;
}
}  // namespace

// Both initial mappings and writable exec resets pass through here. Eagerly
// fill regions dyld can make writable, including initially read-only constants.
// Code and immutable data remain inaccessible until the first verified read.
void* map_packed(const char* path, uint64_t addr, uint64_t len, uint64_t off, int prot, bool writable) {
  auto& a = archive(path);
  if (!len || (addr | len | off) % getpagesize() || off > a.bytes || len > a.bytes - off ||
      (prot != PROT_READ && prot != (PROT_READ | PROT_EXEC) && prot != (PROT_READ | PROT_WRITE)))
    fatal("safari-pager error mapping extent %s", path);
  uint64_t offset = a.first * kFrame + off;
  if (!started) {
    if (ranges == kRegions) fatal("safari-pager error region count");
    for (unsigned i = 0; i < ranges; ++i)
      if (addr < regions[i].base + regions[i].length && regions[i].base < addr + len)
        fatal("safari-pager error overlapping regions");
    unsigned span = (offset + len - 1) / kFrame - offset / kFrame + 1;
    if (span > kFrames + kRegions - slots) fatal("safari-pager error split frame count");
    regions[ranges++] = {addr, len, offset, prot, writable, slots};
    slots += span;
    if (writable) {
      for (unsigned i = offset / kFrame; i <= (offset + len - 1) / kFrame; ++i) {
        if (shared->state[i] == kCold) fill(i);
        if (shared->state[i] != kReady) fatal("safari-pager error data");
      }
    }
  } else {
    bool found = false;
    for (unsigned i = 0; i < ranges; ++i) {
      auto& r = regions[i];
      if (r.base == addr && r.length == len && r.offset == offset && r.prot == prot &&
          r.mutable_data == writable) {
        found = true;
        if (!writable)
          std::fill_n(exposed + r.slot, (offset + len - 1) / kFrame - offset / kFrame + 1, 0u);
      }
    }
    if (!found) fatal("safari-pager error changed mapping");
  }
  return mmap(reinterpret_cast<void*>(addr), len, writable ? prot : PROT_NONE,
              MAP_PRIVATE | MAP_FIXED, backing, offset);
}

// Start once before CPU overlays or guest execution. Children reuse the
// existing worker even during full remaps. CI checks the actual inventory.
void start_pager() {
  if (started) return;
  if (!files || !ranges) fatal("safari-pager error missing archives");
  pthread_t worker;
  if (pthread_create(&worker, nullptr, decode, nullptr)) fatal("safari-pager error decoder");
  pthread_detach(worker);
  started = true;
  logf("safari-pager mapped files=%u regions=%u frames=%u", files, ranges, frames);
}

// A frame may straddle a region boundary. Publish just this intersection.
// A racing thread can retry after the first one finishes the same fault.
static bool expose(const Region& r, size_t i, bool fault) {
  auto* slot = &exposed[r.slot + i - r.offset / kFrame];
  if (!fetch(i)) return false;
  // 0 guarded, 1 readable, 2 handed to an explicit VM operation, PID + 2 publishing.
  // Never wait on the decoder while holding the process-local transition.
  // A fork can copy a pending transition without its owning thread.
  const unsigned publisher = static_cast<unsigned>(syscall(SYS_getpid)) + 2;
  for (;;) {
    unsigned state = __atomic_load_n(slot, __ATOMIC_ACQUIRE);
    if (state == 2) return !fault;
    if (state == 1 && fault) return true;
    if (state == publisher) continue;
    if (__atomic_compare_exchange_n(slot, &state, publisher, false, __ATOMIC_ACQ_REL, __ATOMIC_ACQUIRE)) {
      if (state == 1) {
        __atomic_store_n(slot, 2, __ATOMIC_RELEASE);
        return true;
      }
      break;
    }
  }
  size_t lo = std::max(r.offset, i * kFrame);
  size_t hi = std::min(r.offset + r.length, (i + 1) * kFrame);
  uint64_t at = r.base + (lo - r.offset);
  if (mprotect(reinterpret_cast<void*>(at), hi - lo, r.prot)) {
    logf("safari-pager error mprotect %#llx+%#zx prot=%d errno=%d", (unsigned long long)at, hi - lo, r.prot, errno);
    __atomic_store_n(slot, 0, __ATOMIC_RELEASE);
    return false;
  }
  memobj::bump_maps_gen(at, at + (hi - lo));
  __atomic_store_n(slot, fault ? 1 : 2, __ATOMIC_RELEASE);
  return true;
}

// Protect and code patch paths must never expose an unfilled page by
// bypassing the fault path. Leave final protections to their callers.
bool prepare_packed(uint64_t addr, uint64_t len) {
  if (!started) return true;
  for (unsigned j = 0; j < ranges; ++j) {
    auto& r = regions[j];
    if (r.mutable_data || addr >= r.base + r.length || addr + len <= r.base) continue;
    size_t lo = r.offset + (std::max(addr, r.base) - r.base);
    size_t hi = r.offset + (std::min(addr + len, r.base + r.length) - r.base);
    for (unsigned i = lo / kFrame; i <= (hi - 1) / kFrame; ++i)
      if (!expose(r, i, false)) return false;
  }
  return true;
}

// Only arm64 data reads and instruction fetches on matching immutable
// regions are eligible. Clip first and last frames to the mapping bounds.
bool packed_fault(uint64_t addr, const unsigned char* context, uint64_t remaining) {
  if (!started) return false;
  // A crash inside this handler is silent (SIGSEGV is blocked here), so the first
  // few faults of each process leave a line; a death right after one points here.
  static std::atomic<unsigned> logged{0};
  auto note = [&](const char* what, unsigned long long v) {
    if (logged.fetch_add(1, std::memory_order_relaxed) < 6)
      logf("safari-pager fault pid=%d addr=%#llx %s %#llx", static_cast<int>(syscall(SYS_getpid)),
           (unsigned long long)addr, what, v);
  };
  for (unsigned j = 0; j < ranges; ++j) {
    auto& r = regions[j];
    if (r.mutable_data || addr < r.base || addr - r.base >= r.length) continue;
    for (;;) {
      if (remaining < sizeof(_aarch64_ctx)) { note("no esr record, left", remaining); return false; }
      auto* h = reinterpret_cast<const _aarch64_ctx*>(context);
      if (h->size < sizeof(*h) || h->size > remaining) { note("bad record size", h->size); return false; }
      if (h->magic == ESR_MAGIC && h->size >= sizeof(esr_context)) {
        auto esr = reinterpret_cast<const esr_context*>(context)->esr;
        auto ec = (esr >> 26) & 63;
        if (!(ec == 0x24 && !(esr & (1u << 6))) && !(ec == 0x20 && (r.prot & PROT_EXEC))) {
          note("esr rejected", esr);
          return false;
        }
        break;
      }
      remaining -= h->size;
      context += h->size;
    }
    size_t i = (r.offset + (addr - r.base)) / kFrame;
    note("frame", i);
    bool ok = expose(r, i, true);
    if (!ok) note("not exposed, frame", i);
    return ok;
  }
  return false;
}
}  // namespace idroid::loader
