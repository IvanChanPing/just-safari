// SPDX-License-Identifier: GPL-3.0-or-later
// Host test of kernel/lazycache.cpp: many threads touch the SAME address of an unfilled piece at once. One fills it, the
// others find it full and must simply go again; on_fault used to count those per process and gave a false SIGBUS
// (cloudd, trustd: "piece N, which is full", lazy-boot runs 50896386710..50914761540).
//   g++ -std=c++20 -O1 -pthread -Ikernel tests/host/lazycacheracetest.cpp kernel/lazycache.cpp -o race && ./race DIR
#include <fcntl.h>
#include <pthread.h>
#include <sys/file.h>
#include <signal.h>
#include <sys/mman.h>
#include <sys/stat.h>
#include <unistd.h>

#include <atomic>
#include <cstdarg>
#include <cstdio>
#include <cstdlib>
#include <string>
#include <thread>
#include <vector>

#include "lazycache.h"
#include "log.h"

namespace idroid {
void logf(const char* fmt, ...) {
  char b[700];
  va_list ap;
  va_start(ap, fmt);
  int n = vsnprintf(b, sizeof b, fmt, ap);
  va_end(ap);
  if (n > 0 && std::string(b).find("lazycache: fill ") != 0 && write(2, b, n) + write(2, "\n", 1)) {}
}
}  // namespace idroid

static void on_bus(int, siginfo_t* si, void*) {
  if (idroid::lazycache::on_fault(reinterpret_cast<uint64_t>(si->si_addr), 0)) return;
  if (write(2, "FALSE SIGBUS\n", 13)) {}
  _exit(1);
}

int main(int argc, char** argv) {
  if (argc < 2) return 2;
  constexpr uint64_t kPiece = 262144;
  constexpr int kPieces = 40, kThreads = 24;
  const std::string f = std::string(argv[1]) + "/cache";
  std::vector<char> data(kPiece);
  mkdir((f + ".pieces").c_str(), 0755);
  FILE* full = fopen((f + ".full").c_str(), "w");
  for (int p = 0; p < kPieces; ++p) {
    for (auto& c : data) c = static_cast<char>(p + 1);
    fwrite(data.data(), 1, kPiece, full);
    close(open((f + ".pieces/" + std::to_string(p)).c_str(), O_CREAT | O_TRUNC | O_WRONLY, 0644));
  }
  fclose(full);
  close(open(f.c_str(), O_CREAT | O_WRONLY, 0644));
  if (truncate(f.c_str(), kPiece * kPieces)) return 2;
  FILE* sz = fopen((f + ".pieces/size").c_str(), "w");
  fprintf(sz, "%llu\n", static_cast<unsigned long long>(kPiece));
  fclose(sz);
  if (!idroid::lazycache::is_lazy(f.c_str())) return puts("not lazy"), 2;
  auto* m = static_cast<volatile char*>(mmap(nullptr, kPiece * kPieces, PROT_NONE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0));
  if (!idroid::lazycache::map(f.c_str(), reinterpret_cast<uint64_t>(m), kPiece * kPieces, 0, PROT_READ)) return puts("map"), 2;
  struct sigaction sa {};
  sa.sa_sigaction = on_bus;
  sa.sa_flags = SA_SIGINFO;
  sigaction(SIGBUS, &sa, nullptr);
  pthread_barrier_t bar;
  pthread_barrier_init(&bar, nullptr, kThreads);
  std::atomic<int> bad{0};
  std::vector<std::thread> ts;
  for (int t = 0; t < kThreads; ++t)
    ts.emplace_back([&, t] {
      for (int p = 0; p < kPieces; ++p) {
        // A slow fill (a piece from Apple's CDN takes milliseconds): thread 0 holds the piece's lock, as another
        // process filling it would, until the others have faulted and queue for it.
        int lock = -1;
        if (t == 0) {
          lock = open((f + ".pieces/" + std::to_string(p)).c_str(), O_RDONLY);
          flock(lock, LOCK_EX);
        }
        pthread_barrier_wait(&bar);
        if (t == 0) {
          usleep(10000);
          close(lock);
        }
        if (m[p * kPiece + 0xc] != static_cast<char>(p + 1)) ++bad;
      }
    });
  for (auto& t : ts) t.join();
  printf("%d threads x %d pieces, wrong bytes %d\n", kThreads, kPieces, bad.load());
  return bad ? 1 : 0;
}
