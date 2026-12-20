// SPDX-License-Identifier: GPL-3.0-or-later
// Offline storage stage for a quiescent, CPU-prepared cache. The caller owns
// both directories. Never remove originals or publish an unchecked archive.
// Verify by restoring in reverse frame order and comparing every source byte.
#include <zstd_seekable.h>

#include <fcntl.h>
#include <sys/mman.h>
#include <sys/syscall.h>
#include <sys/stat.h>
#include <unistd.h>

#include <algorithm>
#include <cerrno>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <memory>
#include <string>
#include <vector>

namespace {
constexpr size_t kBlock = 256 * 1024;  // Matches the lossless storage measurement.
constexpr int kLevel = 12;

[[noreturn]] void stop(const char* operation) {
  fprintf(stderr, "safari-pack: %s\n", operation);
  exit(1);
}

size_t checked(size_t value) {
  if (ZSTD_isError(value)) stop(ZSTD_getErrorName(value));
  return value;
}

using File = std::unique_ptr<FILE, decltype(&fclose)>;

File open_file(const std::string& path, const char* mode) {
  File result(fopen(path.c_str(), mode), fclose);
  if (!result) stop(strerror(errno));
  return result;
}

void finish(File& file) {
  if (fflush(file.get()) || fsync(fileno(file.get())) || fclose(file.release())) stop("output sync failed");
}

// One seek table per source file. Each frame has a checksum and can be
// decoded without any preceding frame or external dictionary.
void encode(FILE* input, FILE* output) {
  std::unique_ptr<ZSTD_seekable_CStream, decltype(&ZSTD_seekable_freeCStream)>
      stream(ZSTD_seekable_createCStream(), ZSTD_seekable_freeCStream);
  if (!stream) stop("cannot allocate encoder");
  checked(ZSTD_seekable_initCStream(stream.get(), kLevel, 1, kBlock));
  std::vector<unsigned char> plain(kBlock), packed(ZSTD_CStreamOutSize());
  auto flush = [&](ZSTD_outBuffer& dst) {
    if (fwrite(packed.data(), 1, dst.pos, output) != dst.pos) stop("archive write failed");
  };
  while (size_t n = fread(plain.data(), 1, plain.size(), input)) {
    ZSTD_inBuffer src{plain.data(), n, 0};
    while (src.pos < src.size) {
      ZSTD_outBuffer dst{packed.data(), packed.size(), 0};
      checked(ZSTD_seekable_compressStream(stream.get(), &dst, &src));
      flush(dst);
    }
  }
  if (ferror(input)) stop("source read failed");
  size_t remaining;
  do {
    ZSTD_outBuffer dst{packed.data(), packed.size(), 0};
    remaining = checked(ZSTD_seekable_endStream(stream.get(), &dst));
    flush(dst);
  } while (remaining);
}

// Random reads use the stored offsets. Check each range against the independent
// source before writing a restored file, including the final partial frame.
void verify(FILE* original, FILE* archive, FILE* restore, size_t length) {
  std::unique_ptr<ZSTD_seekable, decltype(&ZSTD_seekable_free)>
      reader(ZSTD_seekable_create(), ZSTD_seekable_free);
  if (!reader) stop("cannot allocate reader");
  // Use the same read-only archive representation as safari_pager.cpp.
  // This also checks the loader's seek table path before shortening the source.
  struct stat st{};
  if (fstat(fileno(archive), &st) || st.st_size <= 0) stop("invalid archive size");
  void* src = mmap(nullptr, st.st_size, PROT_READ, MAP_PRIVATE, fileno(archive), 0);
  if (src == MAP_FAILED) stop(strerror(errno));
  checked(ZSTD_seekable_initBuff(reader.get(), src, st.st_size));
  unsigned count = ZSTD_seekable_getNumFrames(reader.get());
  if (!count || count > length / kBlock + 1)
    stop("wrong archive length");
  std::vector<unsigned char> plain(kBlock), expected(kBlock);
  size_t end = length;
  while (count) {
    --count;
    auto offset = ZSTD_seekable_getFrameDecompressedOffset(reader.get(), count);
    auto n = checked(ZSTD_seekable_getFrameDecompressedSize(reader.get(), count));
    if (n > kBlock || n > end || offset != end - n) stop("invalid frame extent");
    end -= n;
    if (!n) continue;  // A stream ending on a frame boundary may have an empty final frame.
    if (checked(ZSTD_seekable_decompressFrame(reader.get(), plain.data(), plain.size(), count)) != n ||
        pread(fileno(original), expected.data(), n, offset) != static_cast<ssize_t>(n) ||
        memcmp(expected.data(), plain.data(), n) != 0) stop("frame differs from source");
    if (restore && pwrite(fileno(restore), plain.data(), n, offset) != static_cast<ssize_t>(n))
      stop("restore write failed");
  }
  if (end) stop("incomplete frame coverage");
  reader.reset();
  if (munmap(src, st.st_size)) stop("cannot release archive mapping");
}

void publish(const std::string& tmp, const std::string& dest) {
  // Same-directory publication, no clobber. A retry verifies any prior output.
  // Match bsd_fs.cpp. No hard-link permission is needed in app storage.
  if (syscall(SYS_renameat2, AT_FDCWD, tmp.c_str(), AT_FDCWD, dest.c_str(), 1 /*RENAME_NOREPLACE*/)) {
    fprintf(stderr, "safari-pack: publish failed: %s\n", strerror(errno));
    exit(1);
  }
  auto parent = dest.substr(0, std::max<size_t>(1, dest.find_last_of('/')));
  int fd = open(parent.c_str(), O_RDONLY | O_DIRECTORY | O_CLOEXEC);
  if (fd < 0 || fsync(fd) || close(fd)) stop("output directory sync failed");
}
}  // namespace

int main(int argc, char** argv) {
  // Two arguments verify each block in memory before fwprep shortens
  // the staged subcache. The offline comparison mode also writes a copy.
  if (argc != 3 && argc != 4) stop("expected SOURCE ARCHIVE [RESTORED]");
  umask(0077);
  const std::string archive = argv[2], restored = argc == 4 ? argv[3] : "";
  if (archive.empty() || archive.front() != '/' ||
      (argc == 4 && (restored.empty() || restored.front() != '/'))) stop("absolute output paths required");
  auto input = open_file(argv[1], "rb");
  struct stat st{};
  if (fstat(fileno(input.get()), &st) || !S_ISREG(st.st_mode) || st.st_size <= 0) stop("bad source");
  std::string suffix = ".tmp-" + std::to_string(getpid());
  bool create = access(archive.c_str(), F_OK) != 0;
  auto path = create ? archive + suffix : archive;
  if (create) {
    auto output = open_file(path, "wbx");
    encode(input.get(), output.get());
    finish(output);
  }
  auto compressed = open_file(path, "rb");
  if (argc == 3) {
    verify(input.get(), compressed.get(), nullptr, st.st_size);
    if (create) publish(path, archive);
    return 0;
  }
  auto copy = open_file(restored + suffix, "wbx");
  verify(input.get(), compressed.get(), copy.get(), st.st_size);
  if (fchmod(fileno(copy.get()), st.st_mode & 0777)) stop("cannot preserve permissions");
  finish(copy);
  if (create) publish(path, archive);
  publish(restored + suffix, restored);
  return 0;
}
