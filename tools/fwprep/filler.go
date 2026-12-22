// SPDX-License-Identifier: GPL-3.0-or-later

package main

// The filler: what a phone install leaves out, read by range from Apple's IPSW when iOS first needs it. ikernel
// (kernel/lazycache.cpp) asks over the unix socket lazyfill.sock beside the shared cache's files:
//
//	fill NAME OFF LEN   bytes [OFF, OFF+LEN) of the prepared cache file NAME (preparePiece)
//	part VOL INODE OFF LEN  a part of a file, as Apple ships it
//	file VOL INODE      a whole file of a volume (s: System, c: OS cryptex, a: App cryptex), as Apple ships it
//
// answered "ok LEN\n" and the bytes, or "err WHY\n". `fwprep cachefill` serves it beside a running iOS; the phone
// install (phoneinstall.go) serves it itself while it runs newfs_apfs, and fetches the first pieces with it.

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	apfs "github.com/blacktop/go-apfs"
	"golang.org/x/sys/unix"
)

const fillerSocket = "lazyfill.sock"

type filler struct {
	url, work string
	o         Options

	mu      sync.Mutex // everything below
	src     *remoteIPSW
	archive *localIPSW
	images  map[string]*image
	vols    map[string]*apfs.Reader
	files   map[string]*pieceFile
	machos  []uint64 // the cache's images (mainImages)

	asked, served, servedBytes atomic.Int64
	slowEvery                  int64
	slowFor                    time.Duration
}

func newFiller(url, work string) *filler {
	return &filler{url: url, work: work, o: HostOptions(), images: map[string]*image{}, vols: map[string]*apfs.Reader{},
		files: map[string]*pieceFile{}}
}

// open connects to the IPSW, once: at the first request, so that iOS starts without a network when it needs nothing new.
// mu is held.
func (f *filler) open() error {
	if f.archive != nil {
		return nil
	}
	fw := firmwares[phoneDevice]
	if err := os.MkdirAll(f.work, 0o700); err != nil {
		return err
	}
	src, err := openRemoteIPSW(f.url, fw.ipswSize)
	if err != nil {
		return err
	}
	archive, err := parseLocalIPSW(src, fw.ipswSize, fw.members())
	if err != nil {
		return fmt.Errorf("remote IPSW: %w", err)
	}
	f.src, f.archive = src, archive
	return nil
}

// image is a volume's image, opened once. mu is held.
func (f *filler) image(vol string) (*image, error) {
	if im := f.images[vol]; im != nil {
		return im, nil
	}
	if err := f.open(); err != nil {
		return nil, err
	}
	fw := firmwares[phoneDevice]
	member := map[string]string{"s": fw.systemImage, "c": fw.cryptexImage, "a": fw.appCryptexImage}[vol]
	if member == "" {
		return nil, fmt.Errorf("no volume %q", vol)
	}
	im, err := openRemoteMember(f.archive, f.work, member)
	if err != nil {
		return nil, err
	}
	f.images[vol] = im
	return im, nil
}

// volume is a volume's reader. mu is held.
func (f *filler) volume(vol string) (*apfs.Reader, error) {
	if r := f.vols[vol]; r != nil {
		return r, nil
	}
	im, err := f.image(vol)
	if err != nil {
		return nil, err
	}
	r, err := im.reader()
	if err != nil {
		return nil, err
	}
	f.vols[vol] = r
	return r, nil
}

// inode opens a volume's file by its inode.
func (f *filler) inode(vol string, id uint64) (*apfs.File, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, err := f.volume(vol)
	if err != nil {
		return nil, err
	}
	return r.OpenFileID(id)
}

// part is bytes [off, off+n) of a volume's file.
func (f *filler) part(vol string, id, off, n uint64) ([]byte, error) {
	file, err := f.inode(vol, id)
	if err != nil {
		return nil, err
	}
	if size := uint64(file.Size); n == 0 || n > 64<<20 || off >= size || n > size-off {
		return nil, fmt.Errorf("out of range (size %d)", size)
	}
	b := make([]byte, n)
	if got, err := file.ReadAt(b, int64(off)); uint64(got) != n {
		return nil, fmt.Errorf("read %d bytes: %w", got, err)
	}
	return b, nil
}

// rawCache opens a cache file of the OS cryptex. mu is held.
func (f *filler) rawCache(name string) (*apfsFile, error) {
	vol, err := f.volume("c")
	if err != nil {
		return nil, err
	}
	e, err := vol.Lookup(iosCacheDir + "/" + name)
	if err != nil {
		return nil, err
	}
	file, err := vol.OpenFileID(e.ID)
	if err != nil {
		return nil, err
	}
	return &apfsFile{file, uint64(file.Size)}, nil
}

// headerDir is a directory whose dyld_shared_cache_arm64e holds only the real one's header: enough for what goes by the
// cache's UUID (selectCodePatches, saveCPUFile) where the cache's own files are placeholders.
func (f *filler) headerDir() string { return filepath.Join(f.work, "patchdir") }

// cacheFile is a cache file ready for preparePiece.
func (f *filler) cacheFile(name string) (*pieceFile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if pf := f.files[name]; pf != nil {
		return pf, nil
	}
	if f.machos == nil {
		main, err := f.rawCache("dyld_shared_cache_arm64e")
		if err != nil {
			return nil, err
		}
		machos, err := mainImages(main.r)
		if err != nil {
			return nil, err
		}
		hdr := make([]byte, 0x1000)
		if _, err := main.r.ReadAt(hdr, 0); err != nil && err != io.EOF {
			return nil, err
		}
		if err := os.MkdirAll(f.headerDir(), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(f.headerDir(), "dyld_shared_cache_arm64e"), hdr, 0o644); err != nil {
			return nil, err
		}
		selectCodePatches(f.headerDir())
		f.machos = machos
		fmt.Fprintf(os.Stderr, "cachefill: %d images, %d code patches, options %+v\n", len(machos), len(activePatches), f.o)
	}
	file, err := f.rawCache(name)
	if err != nil {
		return nil, err
	}
	meta, err := readPieceMeta(file.r, file.size, f.machos)
	if err != nil {
		return nil, err
	}
	pf := &pieceFile{file, meta}
	f.files[name] = pf
	return pf, nil
}

// piece is bytes [off, off+n) of the prepared cache file name.
func (f *filler) piece(name string, off, n uint64) ([]byte, error) {
	pf, err := f.cacheFile(name)
	if err != nil {
		return nil, err
	}
	if off >= pf.f.size || n > pf.f.size-off {
		return nil, fmt.Errorf("out of range (size %d)", pf.f.size)
	}
	b, err := preparePiece(pf.f.r, pf.meta, off, off+n, f.o)
	if err == nil && uint64(len(b)) != n {
		err = fmt.Errorf("prepared %d bytes", len(b))
	}
	return b, err
}

func (f *filler) fetched() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.src == nil {
		return "IPSW not opened"
	}
	return fmt.Sprintf("IPSW %d requests, %d MiB fetched, %d MiB of it again", f.src.reqs.Load(), f.src.bytes.Load()>>20, f.src.again.Load()>>20)
}

// listenIn listens on dir/lazyfill.sock, however long dir's path is: a socket's address holds 107 characters, and an
// app's files directory plus the cache's is more. The kernel resolves the directory's descriptor in /proc instead.
func listenIn(dir string) (net.Listener, error) {
	d, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	path := filepath.Join(dir, fillerSocket)
	os.Remove(path)
	ln, err := net.Listen("unix", fmt.Sprintf("/proc/self/fd/%d/%s", d.Fd(), fillerSocket))
	if err != nil {
		return nil, err
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false) // d's number is another file's by then
	os.Chmod(path, 0o777)
	return &fillerListener{ln, path}, nil
}

type fillerListener struct {
	net.Listener
	path string
}

func (l *fillerListener) Close() error {
	os.Remove(l.path)
	return l.Listener.Close()
}

// serve answers requests until the listener is closed.
func (f *filler) serve(ln net.Listener) error {
	start := time.Now()
	for {
		c, err := ln.Accept()
		if errors.Is(err, net.ErrClosed) {
			return nil
		}
		if err != nil {
			return err
		}
		go f.answer(c, start)
	}
}

func (f *filler) answer(c net.Conn, start time.Time) {
	defer c.Close()
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil {
		return
	}
	line = strings.TrimSpace(line)
	t0 := time.Now()
	fail := func(err error) {
		fmt.Fprintf(c, "err %s\n", strings.ReplaceAll(err.Error(), "\n", " "))
		fmt.Fprintf(os.Stderr, "cachefill: %q: %v\n", line, err)
	}
	if f.slowEvery > 0 && f.asked.Add(1)%f.slowEvery == 0 {
		time.Sleep(f.slowFor)
	}
	if rest, ok := strings.CutPrefix(line, "part "); ok {
		var vol string
		var id, off, n uint64
		if _, err := fmt.Sscanf(rest, "%s %d %d %d", &vol, &id, &off, &n); err != nil {
			fail(fmt.Errorf("bad request: %w", err))
			return
		}
		b, err := f.part(vol, id, off, n)
		if err != nil {
			fail(err)
			return
		}
		fmt.Fprintf(c, "ok %d\n", n)
		_, err = c.Write(b)
		fmt.Fprintf(os.Stderr, "cachefill: part %s %d %d+%d in %d ms (%v)\n", vol, id, off, n, time.Since(t0).Milliseconds(), err)
		return
	}
	if rest, ok := strings.CutPrefix(line, "file "); ok {
		var vol string
		var id uint64
		if _, err := fmt.Sscanf(rest, "%s %d", &vol, &id); err != nil {
			fail(fmt.Errorf("bad request: %w", err))
			return
		}
		file, err := f.inode(vol, id)
		if err != nil {
			fail(err)
			return
		}
		fmt.Fprintf(c, "ok %d\n", file.Size)
		n, err := io.CopyBuffer(struct{ io.Writer }{c}, io.NewSectionReader(file, 0, file.Size), make([]byte, 1<<20))
		// Cut short, the other side has too few bytes and says so.
		fmt.Fprintf(os.Stderr, "cachefill: file %s %d: %d of %d bytes in %d ms (%v)\n", vol, id, n, file.Size,
			time.Since(t0).Milliseconds(), err)
		return
	}
	var name string
	var off, n uint64
	if _, err := fmt.Sscanf(line, "fill %s %d %d", &name, &off, &n); err != nil {
		fail(fmt.Errorf("bad request: %w", err))
		return
	}
	if !strings.HasPrefix(name, "dyld_shared_cache_arm64e") || strings.ContainsAny(name, "/\\") || n == 0 || n > 64<<20 {
		fail(fmt.Errorf("bad request"))
		return
	}
	b, err := f.piece(name, off, n)
	if err != nil {
		fail(err)
		return
	}
	fmt.Fprintf(c, "ok %d\n", n)
	if _, err := c.Write(b); err != nil {
		fmt.Fprintf(os.Stderr, "cachefill: %s %d: write: %v\n", name, off, err)
		return
	}
	k, sb := f.served.Add(1), f.servedBytes.Add(int64(n))
	fmt.Fprintf(os.Stderr, "cachefill: %s %d+%d in %d ms\n", name, off, n, time.Since(t0).Milliseconds())
	if k%100 == 0 {
		fmt.Fprintf(os.Stderr, "cachefill: %d pieces, %d MiB served in %s; %s\n",
			k, sb>>20, time.Since(start).Round(time.Second), f.fetched())
	}
}

// onlyFiller waits until no other filler serves work, so that the app can start one at every boot of iOS without asking
// whether an earlier one still runs; one whose starter ends while it waits ends too.
func onlyFiller(work string) (*os.File, error) {
	lock, err := os.OpenFile(filepath.Join(work, "filler.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	parent := os.Getppid()
	said := false
	for {
		err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			return lock, nil
		}
		if err != unix.EWOULDBLOCK {
			return nil, err
		}
		if !said {
			said = true
			fmt.Fprintln(os.Stderr, "cachefill: another filler serves this system: waiting for it to end")
		}
		if os.Getppid() != parent {
			return nil, errors.New("another filler serves this system")
		}
		time.Sleep(time.Second)
	}
}

// cacheFill: `fwprep cachefill -remote-ipsw URL -work DIR -socket CACHEDIR/lazyfill.sock`.
func cacheFill(args []string) error {
	fl := flag.NewFlagSet("cachefill", flag.ExitOnError)
	remote := fl.String("remote-ipsw", "", "the IPSW's URL")
	work := fl.String("work", "", "directory for the archive keys and the main cache's header")
	sock := fl.String("socket", "", "unix socket to listen on: lazyfill.sock in the shared cache's directory")
	// For tests: a bad network on purpose. A thread waiting for a slow piece must still be suspendable (signals.cpp SIGBUS).
	slowEvery := fl.Int64("slow-every", 0, "test: answer every Nth request late (0: never)")
	slowFor := fl.Duration("slow-for", 2500*time.Millisecond, "test: how late")
	fl.Parse(args)
	if *remote == "" || *work == "" || filepath.Base(*sock) != fillerSocket {
		return fmt.Errorf("usage: fwprep cachefill -remote-ipsw URL -work DIR -socket CACHEDIR/%s", fillerSocket)
	}
	if err := os.MkdirAll(*work, 0o700); err != nil {
		return err
	}
	lock, err := onlyFiller(*work)
	if err != nil {
		return err
	}
	defer lock.Close()
	f := newFiller(*remote, *work)
	f.slowEvery, f.slowFor = *slowEvery, *slowFor
	ln, err := listenIn(filepath.Dir(*sock))
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "cachefill: listening on %s\n", *sock)
	return f.serve(ln)
}
