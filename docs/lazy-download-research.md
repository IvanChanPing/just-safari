# Just Safari: downloading only what iOS uses — research (2026-12-19)

Owner's order: (1) research HOW this kind of problem is solved, (2) research how to do research properly,
(3) then do the research we need. No CI runs, no code changes in this pass. Sources saved under
`/mnt/HC_Volume_105518598/tmp/js-research/`.

## 1. How this class of problem is solved (prior art)

Problem class: a program needs a small part of a very large disk image; downloading the whole image first
is the cost. Industry calls this **lazy pulling / lazy loading / streaming install**.

| System | How it works | Source |
|---|---|---|
| SOCI (AWS, in production) | External **index** of where each file sits in the unmodified compressed archive; a FUSE filesystem fetches a file's bytes by **HTTP range request on first access**, keeps a **local cache**, **prefetches** neighbours in the background, and **falls back to a full download** if anything fails. Decision rule: measure **access density**; lazy wins for big images at every density because fetch overlaps with running. | soci.md (Thompson et al., Amazon) |
| eStargz / Stargz Snapshotter | Same, plus **prioritized files**: a profiling run records every file the workload touches, in order; those are fetched first in one request, the rest lazily. | estargz.md (containerd) |
| Android IncFS | Kernel filesystem that runs an app while its files are still downloading (adb incremental, Play game streaming). | incfs.md (source.android.com) |
| Slacker, DADI, Nydus | Lazy block/chunk-level fetch (cited in SOCI paper related work). | soci.md refs |
| Debloaters (SlimToolKit, Cimplifier) | **Delete** whatever a trace did not see. Failed on more than half of the top-20 containers: tracing **misses accesses** and **starts too late to see startup**. BAFFS fixes it by recording at the **filesystem layer**, from the first access. | debloat-fs.md (Zhang et al., arXiv 2305.04641) |

**Lesson:** nobody ships "keep only what the trace saw". Production systems all do **index + prefetch the
measured working set + fetch the rest on first use + local cache + full-download fallback**. My plan A was
the debloater pattern, the one the literature shows failing.

## 2. How to research properly (method used here)

- Pólya (How to Solve It): understand the unknown, the data, the conditions; find a **related problem already
  solved**; then plan; look back. (polya.md)
- Garousi et al. multivocal review guidelines (arXiv 1707.02553): write **specific, measurable research
  questions** first; search formal + grey literature (docs, source code); refine search terms from a
  pre-search; **stop at saturation**; judge sources by authority/method/date; keep **traceability** from each
  finding to its source. (mlr.md, Guidelines 4, 6-8, 11, 12)
- Wohlin snowballing: start from a diverse seed set, follow references back and citations forward until
  nothing new appears. (snow.md)
- Applied: section 1 = related solved problem; section 3 = research questions answered from primary sources
  (our own source code, Android source, papers), each with its source.

## 3. Research questions and answers

**RQ1. Can every byte iOS reads be located inside Apple's download without downloading the rest?** YES (code).
- AEA archive: each 1 MiB plaintext segment has its own key (cluster PRK + index), its own HMAC, its own
  compression and checksum; it is decrypted alone. Cluster headers (one per 256 MiB) list every segment's
  sizes, chained by HMAC = a ready-made index. `tools/fwprep/aea/reader.go` (NewReader walks only headers;
  ReadAt decrypts only touched segments), `aea/decrypt.go` decrypt/walkSegments.
- fwprep reads the archive through an `io.ReaderAt`; an HTTP-range `ReaderAt` gives SOCI-style random access
  to Apple's CDN file with no new format. (`openImageSource(path, io.ReaderAt, size)`, journal 2026-12-19.)
- APFS layer: fwprep uses github.com/blacktop/go-apfs (image.go). Compressed files (decmpfs) are stored in
  **64 KiB chunks, each compressed alone**, with a chunk offset table (`tools/fwprep/decmpfs.go` header).
  So file page -> chunk -> resource-fork range -> APFS blocks -> AEA segment is computable.

**RQ2. Where do file contents get read, so a fetch-on-first-use hook catches everything?** (code)
- iOS's own opens: `kernel/bsd.cpp` open path (ILOG "open X -> fd"), paths via `kernel/path.cpp` resolve.
- ikernel's own direct opens: ~45 `open()` sites (loader.cpp program/cache loading, codesign.cpp,
  proc.cpp...). Reads/mmaps after open go to the host fd: **page faults on a mapped file never reach ikernel**.
- Therefore two levels: (a) **fetch whole file at open** catches everything that opens (all paths must be
  covered); (b) **page-level** only where ikernel maps memory itself (the shared cache, loader.cpp
  map_shared_cache) or via a fault hook.

**RQ3. Can the on-phone shared-cache rewrite be applied piece by piece?** YES with small metadata (code).
- `tools/fwprep/cache.go`: slide info v5 is a per-page table; rebase chains stay in their page
  (applySlideV5); tpidrro/PAuth/LDAPR rewrites are per 4-byte instruction; stub rewrite matches 2
  instructions (8 bytes, can cross a page edge); code patches are fixed addresses with SHA-256 checks.
- Needs per page: the slide-info table, mapping table, image headers (small, fetch first).
- Rewrite depends on the phone CPU (Options NoPauth/Ldar/NoLse2) and must start from Apple's bytes on the
  phone; we cannot serve pre-rewritten Apple code from our own server.

**RQ4. What can do the fetching on an unrooted Android phone?** (Android source)
- userfaultfd: **not available** to app processes. AOSP `system/sepolicy` main: `userfaultfd_use()` is granted
  only to `zygote` and `app_zygote`; the macro adds `neverallow { domain -$1 }` for everyone else.
  (sep_public_te_macros lines 168-180, sep_private_zygote.te:27, sep_private_app_zygote.te:63.)
- Fault trap in ikernel: exists and is used for lazy memory already (`kernel/signals.cpp` SIGSEGV ->
  `memobj::on_remote_fault`), so "map missing cache pages PROT_NONE, fill on fault" follows existing code.
- AppFuse (`StorageManager.openProxyFileDescriptor`): per-file FUSE fd whose reads call back into the app;
  `libappfuse/FuseAppLoop.cc` ReplyOpen sets no open flags (no direct-I/O). One fd per file, not a tree.
  Whether mmap of such an fd works on a phone: NOT verified.
- Channel to the app: ikernel already talks to the app over its panel socket (`kernel/hostlink.h`).

**RQ5. How is the working set recorded properly?** (prior art + code)
- Prior art records at the filesystem layer from the first access (BAFFS, stargz optimize, SOCI debug log).
- Ours: `ikernel --log path` (main.cpp:124) logs every path resolution and open from boot, per program
  (`--only`), i.e. the filesystem-layer record; page-level use by mincore after the session.
- What measure3 used (atime) is file-granular: Maps binary 31.8 MB "read" but 0.13 MB in memory.

**RQ6. Failure handling?** (prior art + code)
- AEA verifies every segment (HMAC + checksum) -> a bad download is detected, never used.
- SOCI pattern: fetch failure -> retry -> full download fallback; IncFS/Play: keep downloading in background.
- Offline with a missing piece: the iOS program waiting on it would stall; needs a policy (see open items).

## 4. What the research says the design is

SOCI pattern mapped onto iDroid:
1. **Index**: AEA cluster headers + APFS metadata + decmpfs chunk tables + cache slide/mapping tables
   (small; fetched first, from Apple).
2. **Prefetch**: the working set recorded at the filesystem layer (ikernel path log from boot) on real use,
   fetched during setup.
3. **Fetch on first use**: in ikernel — whole file at open for normal files; page-level fault fill for the
   shared cache, with the per-page rewrite.
4. **Cache**: fetched pieces kept on the phone, never fetched twice.
5. **Fallback / background**: finish the rest in the background on Wi-Fi (IncFS/Play model), or full download.

## 5. Open items (each a defined question, not a fishing run)

- O1 Size: how many 1 MiB AEA segments does the measured working set span? Needs a per-page map (mincore)
  of the session + the RQ1 mapping. Decides whether page-level is worth it for the shared cache.
- O2 Coverage of ikernel's ~45 direct opens: list each and check it goes through one hookable place.
- O3 mmap over AppFuse on a phone (only if AppFuse is chosen over an ikernel hook).
- O4 Offline policy (user decision): block, show a message, or require background completion.

## 6. How to plan it (research, 2026-12-19)

Sources (saved in tmp/js-research): Boehm, "Spiral Development: Experience, Principles, and Refinements",
CMU/SEI-2000-SR-008 (spiral2.txt); Winters/Ubl, "Design Docs at Google" (designdocs.md); Pinter, software
engineering lecture 10 "planning" incl. Cockburn's walking skeleton and risk registers (planning-lecture.md);
"Spike (software development)", Wikipedia (spike.md).

What they say:
- **Plan by risk, not by feature list** (Boehm): a risk = something that can make the project miss its goals;
  list them, rank by impact x likelihood, give each a mitigation; "the risk that technology is unready may be
  mitigated by an appropriate prototype implementation in an early spiral cycle". Every cycle does:
  objectives + constraints -> alternatives -> risk identification and resolution -> review -> commitment to
  proceed. How much effort/detail each activity gets is set by risk (too little = surprises later, too much =
  waste). Hazard: phases that leave a key stakeholder out (here: the owner reviews before each commitment).
- **Write a design doc before building** (Google): context and scope (facts only), goals and NON-goals
  (things that could be goals but are deliberately not), the design with its trade-offs, **alternatives
  considered and why rejected**, cross-cutting concerns (security, privacy, observability). Not an
  implementation manual. "I tried it out and it works" (a prototype) is a strong argument inside the doc.
  Update the doc when reality differs.
- **Risk register** (lecture): table of risk, impact, likelihood, score, mitigation, owner.
- **Retire technical unknowns with spikes**: smallest possible program to answer one question, time-boxed,
  results written down; overuse = avoiding decisions; default to thin slices.
- **Walking skeleton** (Cockburn): "a tiny implementation of the system that performs a small end-to-end
  function ... it should link together the main architectural components" - built before the full feature,
  to prove the parts work together.

Planning procedure that follows (to be applied next, with owner review at each commitment point):
1. Design doc: context, goals, non-goals, design (section 4), alternatives considered (plan A whole-file,
   AppFuse, userfaultfd, full download), cross-cutting concerns (Apple licensing: fetch from Apple only;
   integrity; offline; battery/data; observability via the imelog sink).
2. Risk register from sections 3 and 5 (O1-O4 + any new ones), scored; each gets a mitigation and, where it is
   a technical unknown, one time-boxed spike with a written question and pass/fail answer.
3. Order work riskiest-first; owner reviews and commits before each cycle.
4. First build = walking skeleton: one file fetched from Apple's CDN by range, decrypted, placed, and opened by
   iOS through the ikernel hook, end to end; then widen.
