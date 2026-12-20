// SPDX-License-Identifier: GPL-3.0-or-later
// ARM64 measurement only. The first loader owns a decoder thread. Forked
// tasks share its completed frames and request words, with local protections.
#include "log.h"

#include <signal.h>
#include <asm/sigcontext.h>
#include <linux/futex.h>
#include <pthread.h>
#include <sys/mman.h>
#include <sys/syscall.h>
#include <unistd.h>
#include <zstd_seekable.h>

#include <algorithm>
#include <cerrno>
#include <climits>
#include <cstdio>
#include <cstring>
#include <string>

namespace idroid::loader {
namespace {
constexpr size_t kFrame = 256 * 1024;
constexpr size_t kLimit = 4096;  // 1 GiB maximum for this one subcache.
constexpr timespec kTimeout{30, 0};  // Bound waits if the parent exits mid-read.
enum : unsigned { kCold, kRequested, kReady, kError };
struct Requests {
  unsigned generation;
  unsigned state[kLimit];
};
Requests* shared;
ZSTD_seekable* reader;
unsigned frames;
int backing = -1;
unsigned char* output;
uint64_t base, length, start;

void wake(unsigned* word) {
  syscall(SYS_futex, word, FUTEX_WAKE, INT_MAX, nullptr, nullptr, 0);
}

// One worker handles every process. Read generation before scanning so a
// request racing the scan invalidates FUTEX_WAIT. CI rejects any decode error.
void* decode(void*) {
  for (;;) {
    unsigned before = __atomic_load_n(&shared->generation, __ATOMIC_ACQUIRE);
    for (unsigned i = 0; i < frames; ++i) {
      auto* state = &shared->state[i];
      if (__atomic_load_n(state, __ATOMIC_ACQUIRE) != kRequested) continue;
      size_t n = ZSTD_seekable_decompressFrame(reader, output + i * kFrame, kFrame, i);
      bool ok = n == ZSTD_seekable_getFrameDecompressedSize(reader, i) && !ZSTD_isError(n);
      logf("safari-pager %s frame=%u bytes=%zu", ok ? "ready" : "error", i, n);
      __atomic_store_n(state, ok ? kReady : kError, __ATOMIC_RELEASE);
      wake(state);
    }
    syscall(SYS_futex, &shared->generation, FUTEX_WAIT, before, nullptr, nullptr, 0);
  }
}
}  // namespace

// Called for the first load and full remaps. Only the worker writes the
// backing store. The pager test compares the archive to the prepared original.
void* map_linkedit(const char* path, uint64_t address, uint64_t size, uint64_t file_offset) {
  if (backing < 0) {
    auto archive = std::string(path) + ".map";  // Excluded by is_cache_file.
    FILE* file = fopen(archive.c_str(), "rb");
    reader = ZSTD_seekable_create();
    if (!file || !reader || ZSTD_isError(ZSTD_seekable_initFile(reader, file)))
      fatal("safari-pager error opening archive");
    frames = ZSTD_seekable_getNumFrames(reader);
    if (!frames || frames > kLimit || !size || size % getpagesize()) fatal("safari-pager error size");
    size_t bytes = 0;
    for (unsigned i = 0; i < frames; ++i) {
      size_t n = ZSTD_seekable_getFrameDecompressedSize(reader, i);
      if (n > kFrame || (i + 1 < frames && n != kFrame) ||
          ZSTD_seekable_getFrameDecompressedOffset(reader, i) != bytes)
        fatal("safari-pager error frame layout");
      bytes += n;
    }
    if (file_offset % getpagesize() || file_offset > bytes || size > bytes - file_offset)
      fatal("safari-pager error invalid archive extent");
    backing = syscall(SYS_memfd_create, "safari-linkedit", 1);
    if (backing < 0 || ftruncate(backing, frames * kFrame)) fatal("safari-pager error backing");
    output = static_cast<unsigned char*>(mmap(nullptr, frames * kFrame, PROT_READ | PROT_WRITE,
                                              MAP_SHARED, backing, 0));
    shared = static_cast<Requests*>(mmap(nullptr, sizeof(Requests), PROT_READ | PROT_WRITE,
                                        MAP_SHARED | MAP_ANONYMOUS, -1, 0));
    if (output == MAP_FAILED || shared == MAP_FAILED) fatal("safari-pager error shared memory");
    base = address;
    length = size;
    start = file_offset;
    pthread_t worker;
    if (pthread_create(&worker, nullptr, decode, nullptr)) fatal("safari-pager error decoder");
    pthread_detach(worker);
    logf("safari-pager mapped bytes=%zu frames=%u", bytes, frames);
  }
  if (address != base || size != length || start != file_offset) fatal("safari-pager error changed mapping");
  return mmap(reinterpret_cast<void*>(address), size, PROT_NONE, MAP_SHARED | MAP_FIXED, backing, start);
}

// AArch64 data abort from a read only. Preserve real writes and bad jumps.
bool linkedit_fault(uint64_t addr, const unsigned char* context, size_t remaining) {
  if (addr < base || addr - base >= length) return false;
  for (;;) {
    if (remaining < sizeof(_aarch64_ctx)) return false;
    auto* h = reinterpret_cast<const _aarch64_ctx*>(context);
    if (h->size < sizeof(*h) || h->size > remaining) return false;
    if (h->magic == ESR_MAGIC && h->size >= sizeof(esr_context)) {
      auto esr = reinterpret_cast<const esr_context*>(context)->esr;
      if (((esr >> 26) & 63) != 0x24 || (esr & (1u << 6))) return false;
      break;
    }
    remaining -= h->size;
    context += h->size;
  }
  // Frames start at file zero. Intersect each with the actual mapping so
  // the first frame cannot change protections on the preceding segment.
  size_t i = (start + (addr - base)) / kFrame;
  auto* state = &shared->state[i];
  unsigned expected = kCold;
  if (__atomic_compare_exchange_n(state, &expected, kRequested, false, __ATOMIC_ACQ_REL, __ATOMIC_ACQUIRE)) {
    __atomic_add_fetch(&shared->generation, 1, __ATOMIC_RELEASE);
    wake(&shared->generation);
  }
  while (__atomic_load_n(state, __ATOMIC_ACQUIRE) == kRequested) {
    if (syscall(SYS_futex, state, FUTEX_WAIT, kRequested, &kTimeout, nullptr, 0) < 0 &&
        errno != EINTR && errno != EAGAIN) return false;
  }
  if (__atomic_load_n(state, __ATOMIC_ACQUIRE) != kReady) return false;
  size_t lo = std::max(start, i * kFrame);
  size_t hi = std::min(start + length, (i + 1) * kFrame);
  return mprotect(reinterpret_cast<void*>(base + (lo - start)), hi - lo, PROT_READ) == 0;
}
}  // namespace idroid::loader
