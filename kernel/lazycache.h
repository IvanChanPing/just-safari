// SPDX-License-Identifier: GPL-3.0-or-later
#pragma once

// lazycache — the shared cache's files kept a piece at a time (Just Safari, 2026-12-21).
//
// Why: a phone with 3 GB free cannot hold the 6.25 GB of cache files Safari's boot touches parts
// of (docs/lazy-cache-plan.md). A cache file FILE is "lazy" when the directory FILE.pieces exists
// beside it. FILE itself is then only a placeholder of the right size (stat, the guest's dev/ino),
// and its bytes live in FILE.pieces/<n>: piece n holds bytes [n*P, (n+1)*P) of FILE (P = FILE.pieces/size,
// default kPiece = 1 MiB), and is an
// empty file until the piece is first needed. With FILE.pieces/orders, neighbouring pieces are one: a digit per piece, 0 to 6,
// and a piece of order k is 2^k of them, aligned, in the file named after the first (each file is an inode and each a
// mapping: 48000 pieces were 186 MiB of inodes on a phone's f2fs).
//
// How: every mapping of a lazy file is made of one mmap per piece, with the mapping's own
// protection, so mprotect, fork and exec behave as for a whole file. Touching a piece that is
// still empty is a read past its file's end: SIGBUS. on_fault fills that piece in place (the same
// inode every process maps, so every process sees it at once) and the instruction runs again.
// ikernel's own copies of guest memory (process_vm_readv / writev) do not fault: they call
// prefill first. Filling (slice 1 of the plan): copy the piece from FILE.full, a whole copy kept
// beside it. Later slices fetch it from Apple's IPSW instead.
//
// Observability: every fill is logged ("lazycache: fill ..."), as is any host syscall that fails
// with EFAULT while lazy files are mapped (note_efault): a guest buffer in an empty piece that a
// host call read without faulting.

#include <cstddef>
#include <cstdint>
#include <sys/types.h>

namespace idroid::lazycache {

constexpr uint64_t kPiece = 1ull << 20;

// Forget every lazy file and mapping (a new shared cache is being mapped).
void reset();
// Whether host_path is lazy (host_path.pieces is a directory).
bool is_lazy(const char* host_path);
// pread of a lazy file: fills the pieces it reads.
ssize_t read(const char* host_path, void* buf, size_t n, uint64_t off);
// mmap MAP_PRIVATE|MAP_FIXED of [file_off, file_off + size) of a lazy file at addr, one mmap per
// piece, and remember it for on_fault. False (errno set) when a piece cannot be mapped.
bool map(const char* host_path, uint64_t addr, uint64_t size, uint64_t file_off, int prot);
// SIGBUS at addr: if addr is in a lazy mapping and its piece was empty, fills it; true when the
// faulting instruction can run again.
bool on_fault(uint64_t addr, uint64_t pc);
// Fills every empty piece under [addr, addr + len) of a lazy mapping (before a copy that must
// not fault). Cheap when the range is not a lazy mapping.
void prefill(uint64_t addr, uint64_t len);
// Whether [addr, addr + len) can be read without filling a piece. For reads that are not worth a download: what is in an
// empty piece no process has ever seen.
bool filled(uint64_t addr, uint64_t len);
// A file a phone install left out (tools/fwprep/phoneinstall.go) has its name, size and mode but no contents, and an
// extended attribute that says where they are: "s 123", volume and inode in Apple's image, or "x s 123" for a file iOS
// opens at every boot and does without unless it runs it. file() fetches the contents from the filler before host_path is
// opened (run: executed or mapped as a program). True when the file can be opened: it is whole, or was never lazy.
bool file(const char* host_path, bool run);
// host_path is about to be opened with O_TRUNC: its contents will be the guest's own.
void file_replaced(const char* host_path);
// Holed files: large files iOS reads a small part of (tools/fwprep/phone/holes.txt: the emoji font, the symbols' images).
// Each is one sparse file of its real size; an extended attribute has a bit for each 128 KiB that is there. The rest is
// fetched before a read of it, and is PROT_NONE where the file is mapped until it is touched. The list is
// /System/Library/Caches/idroid/holes, a line for each: "<volume> <inode> <size> <path in the root>".
void load_holes(const char* list_host_path, const char* root);
// The guest is about to read len bytes at off (-1: at the descriptor's position) of fd. False: they cannot be had.
bool before_read(int fd, int64_t off, uint64_t len);
// The guest mapped [addr, addr + len) from fd at off with prot: protects what is not there yet (or fetches it, for a
// mapping it may write or run). False: it cannot be had.
bool mapped(int fd, uint64_t addr, uint64_t len, uint64_t off, int prot);
// SIGSEGV at addr: true when it was such a part and the access can go again.
bool on_hole_fault(uint64_t addr);
// Fetches and opens the parts under [addr, addr + len): before the guest changes its protection or maps it a second time.
void open_holes(uint64_t addr, uint64_t len);
// [addr, addr + len) is unmapped or mapped anew.
void forget(uint64_t addr, uint64_t len);
// A new program takes this process's memory: no holed file is mapped any more.
void forget_all();
// All of host_path is needed (a copy of the file).
bool whole(const char* host_path);
// A host syscall failed with EFAULT.
void note_efault();

}  // namespace idroid::lazycache
