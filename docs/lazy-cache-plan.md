# Lazy shared cache — plan (owner order 2026-12-21: "rewrite the setup to work with less")

Goal: iOS boots to SpringBoard and Safari on a phone with 3 GB free. The shared cache (85 files, 6.25 GB unpacked)
is never stored whole; each piece is fetched from Apple's IPSW the first time iOS touches it.

Why: the minimal-boot loop (runs 50689203109, 50690859319) kept whole subcache files one at a time; after 51 of them
(4.3 GB) launchd still faulted in the next one, at each subcache's start. Whole files cannot fit.

## What the code does today (read 2026-12-21)
- kernel/loader.cpp map_cache_file: every cache file's mappings are mmap'd MAP_PRIVATE|MAP_FIXED from the host file
  at the addresses in its mapping table; writable mappings remembered (g_wr_maps) and re-mapped per exec.
- kernel/proc.cpp:1259: every exec calls loader::reset_and_map_shared_cache -> each guest process maps the cache itself.
- kernel/signals.cpp:1701: SIGSEGV first tries vm::write_held, memobj::on_remote_fault, handle_write_fault — before the
  "host fault" path, whatever the pc. on_remote_fault (memobj.cpp:2966) already mmaps a range lazily in signal context:
  the precedent for filling cache pages on first touch.
- tools/fwprep/cache.go prepares each cache file in place after unpacking: applySlideV5 (per 16 KiB page via
  page_starts), rewriteTpidrro (per instruction), rewriteCode (per Mach-O image: needs the image's load commands),
  applyCodePatches (fixed addresses), with HostOptions() taken from the phone's CPU.
- tools/fwprep/remoteipsw.go reads any byte range of any file in the IPSW by HTTP Range (zip -> AEA segment -> APFS
  extent / decmpfs chunk) — 15 MB install proven on CI.

## Design
1. Setup (fwprep install -remote-ipsw): as today, plus for every cache file: a sparse file of its full size (no blocks
   on disk), and a fill map beside it (one bit per 64 KiB chunk, shared, mmap'd by everyone).
2. Filler (new `fwprep cachefill`, Go, started by the app before ikernel, unix socket): request = (file, chunk).
   Reads the chunk from the IPSW by range, applies exactly the cache.go transforms that touch that chunk (slide v5 for
   its pages, tpidrro/code rewrite for the instructions of the images whose text it holds, code patches inside it),
   pwrites it into the sparse file, sets its bit, answers. Same transforms, same options as a whole install.
3. ikernel: map_cache_file maps chunks whose bit is set as today and the rest PROT_NONE (one mmap per run of chunks).
   SIGSEGV in a PROT_NONE cache chunk -> lazycache::on_fault (beside on_remote_fault): ask the filler over the
   socket, wait, mmap MAP_FIXED that chunk from the file with the mapping's prot, return (the instruction retries).
   reset_and_map_shared_cache does the same per exec. Every fault and fill is logged (ikernel.log -> imelog upload).
4. Later, only if needed: a size cap with eviction (punch holes) — not in the first version (a chunk mapped in a
   running process must not be punched).

## Unknowns, each checked by a slice before the next
- U1 can ikernel take the fault, mmap from the file and resume, in every guest process, also for ikernel's own reads
  of cache memory (apply_cache_words, restore_metal_compositor)? -> slice 1.
- U2 does anything read cache files with read()/pread() instead of memory? -> slice 1 logs every such read.
- U3 can rewriteCode run on one chunk (images spanning chunks; load commands in another chunk)? -> slice 2 compares
  per-chunk output with whole-file output, byte for byte.
- U4 is a boot with network fills fast enough (no timeout in launchd/SpringBoard watchdogs)? -> slice 3 timings.

## Slices (all on the GitHub arm runner first; the phone gets a build only after slice 3 reaches SpringBoard + Safari)
1. ikernel lazy mapping with the filler reading from a FULL local copy (no network): boot to SpringBoard. Pass =
   SpringBoard running, fault/fill counts in the log.
2. Filler transforms per chunk: every chunk iOS touched in slice 1, prepared lazily, equals the same bytes of a whole
   prepared install. Pass = 0 differing bytes.
3. Filler from Apple's IPSW by range (no local copy): boot to SpringBoard and open Safari. Pass = Safari page loads;
   report bytes on disk and fetched.
4. App: start the filler, build our own ikernel (scripts/build.sh) into the APK, ship.

## Rattle (owner: use when possible)
The rattle binary on the box (tmp/rattle-20261220-1507) builds x86-64 Linux programs only: it cannot produce the
phone's arm64 code, so the filler and ikernel stay Go and C++. It fits slice 2's byte-for-byte checker if that runs
on the box; the checker runs on the arm runner, so it is Go too unless an x86 runner is added.

## The owner's other idea (2026-12-21): Safari's engine from iDroid, in our browser
Owner, 2026-12-21: "I meant Safari's engine from iDroid" = Apple's own iOS Safari binaries exactly as iDroid runs them
(24B156: MobileSafari plus the WebKit inside the real Safari engine, i.e. Apple's iOS build in the shared cache). Not the
WebKit Apple gives out to developers (open-source webkit.org, WPE, WebKitGTK): that is not Safari's engine. iDroid's
ikernel runs one iOS program at a time ("ikernel: runs one iOS program from the firmware root", kernel/main.cpp:3).
Running that engine under ikernel with stub services in place of the daemons it talks to, instead of a whole iOS boot,
and showing it inside our browser is the idea. It needs the same shared cache,
so it rests on this lazy cache too. Not started; revisited after slice 3.
