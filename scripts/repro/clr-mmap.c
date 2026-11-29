// clr-mmap.c: the memory and scheduler calls that the .NET runtime (CLR) makes, one by one.
// Build: gcc -O1 -static -pthread -o clr-mmap clr-mmap.c
// Every result is written with write(2) as a line "R <test> <what> ...". A fault is caught with a
// SIGSEGV handler (siglongjmp) and printed with its si_code (1 = SEGV_MAPERR: no mapping at all,
// 2 = SEGV_ACCERR: mapped, access not allowed) and its address, so the program goes on.
#define _GNU_SOURCE
#include <errno.h>
#include <pthread.h>
#include <sched.h>
#include <setjmp.h>
#include <signal.h>
#include <stdarg.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/syscall.h>
#include <unistd.h>

#define KB 1024UL
#define MB (1024UL * KB)
#define GB (1024UL * MB)
#define CHUNK (64 * KB) /* the allocation granularity of the CLR (64 KB) */

static void out(const char *fmt, ...)
{
    char b[512];
    va_list ap;
    va_start(ap, fmt);
    int n = vsnprintf(b, sizeof b, fmt, ap);
    va_end(ap);
    if (n > (int)sizeof b - 1) n = sizeof b - 1;
    if (n > 0) {
        ssize_t w = write(1, b, n);
        (void)w;
    }
}

/* ---- fault probe ---- */
static __thread sigjmp_buf *tjb;
static __thread volatile int t_code;
static __thread volatile uintptr_t t_addr;

static void on_segv(int sig, siginfo_t *si, void *uc)
{
    (void)sig; (void)uc;
    t_code = si->si_code;
    t_addr = (uintptr_t)si->si_addr;
    if (tjb) siglongjmp(*tjb, 1);
    _exit(139);
}

/* write one byte; returns 0 ok, else si_code of the fault (1 MAPERR, 2 ACCERR) */
static int wr(volatile unsigned char *p, unsigned char v)
{
    sigjmp_buf jb;
    tjb = &jb;
    if (sigsetjmp(jb, 1)) { tjb = 0; return t_code ? t_code : -1; }
    *p = v;
    tjb = 0;
    return 0;
}
static int rd(volatile unsigned char *p, int *v)
{
    sigjmp_buf jb;
    tjb = &jb;
    if (sigsetjmp(jb, 1)) { tjb = 0; return t_code ? t_code : -1; }
    *v = *p;
    tjb = 0;
    return 0;
}

/* write each page of [p, p+len) and read it back; returns number of faults, first one printed */
static int fill(const char *test, unsigned char *p, size_t len, unsigned char v)
{
    int bad = 0;
    for (size_t o = 0; o < len; o += 4096) {
        size_t off = o ? o : 0x20; /* the first write of each range is at +0x20 as in the faults of the CLR */
        int c = wr(p + off, v);
        int got = -1;
        if (c == 0) c = rd(p + off, &got);
        if (c || got != v) {
            if (bad == 0)
                out("R %s FAULT-or-mismatch at %p (base+0x%zx) code=%d got=%d want=%d\n", test, (void *)(p + off), off, c, got, v);
            bad++;
        }
    }
    return bad;
}

static void *rsv(size_t len, int extra)
{
    return mmap(0, len, PROT_NONE, MAP_PRIVATE | MAP_ANONYMOUS | extra, -1, 0);
}

/* ---- T1: reserve, commit a sub range with mprotect, write ---- */
static void t1(size_t total)
{
    char nm[32];
    snprintf(nm, sizeof nm, "T1-%zuGB", total / GB);
    unsigned char *base = rsv(total, MAP_NORESERVE);
    if (base == MAP_FAILED) { out("R %s reserve FAILED errno=%d (%s)\n", nm, errno, strerror(errno)); return; }
    out("R %s reserve ok at %p\n", nm, base);
    size_t offs[] = {0, 1 * MB, 100 * MB, total / 2, total - 8 * MB};
    for (unsigned i = 0; i < sizeof offs / sizeof offs[0]; i++) {
        size_t sz = 4 * MB;
        int r = mprotect(base + offs[i], sz, PROT_READ | PROT_WRITE);
        if (r) { out("R %s mprotect off=0x%zx len=4MB FAILED errno=%d (%s)\n", nm, offs[i], errno, strerror(errno)); continue; }
        int bad = fill(nm, base + offs[i], sz, 0x5a);
        out("R %s commit off=0x%zx len=4MB write+read faults=%d\n", nm, offs[i], bad);
    }
    int c = wr(base + 5 * MB, 1);
    out("R %s write in still PROT_NONE part: si_code=%d (Linux: 2)\n", nm, c);
    munmap(base, total);
}

/* ---- T2: MAP_FIXED over part of the reservation (decommit), then commit again ---- */
static void t2(void)
{
    unsigned char *base = rsv(1 * GB, MAP_NORESERVE);
    if (base == MAP_FAILED) { out("R T2 reserve FAILED errno=%d\n", errno); return; }
    int r = mprotect(base, 8 * MB, PROT_READ | PROT_WRITE);
    out("R T2 mprotect 8MB rc=%d errno=%d\n", r, r ? errno : 0);
    out("R T2 fill1 faults=%d\n", fill("T2", base, 8 * MB, 1));
    void *q = mmap(base + 2 * MB, 2 * MB, PROT_NONE, MAP_PRIVATE | MAP_ANONYMOUS | MAP_FIXED | MAP_NORESERVE, -1, 0);
    out("R T2 mmap FIXED PROT_NONE over middle 2MB: %s (%p)\n", q == (void *)(base + 2 * MB) ? "ok" : "FAILED", q);
    out("R T2 write into decommitted middle: si_code=%d (Linux: 2)\n", wr(base + 2 * MB + 0x20, 1));
    out("R T2 write into the head still committed: si_code=%d (Linux: 0)\n", wr(base + 0x20, 2));
    out("R T2 write into the tail still committed: si_code=%d (Linux: 0)\n", wr(base + 5 * MB, 2));
    r = mprotect(base + 2 * MB, 2 * MB, PROT_READ | PROT_WRITE);
    out("R T2 mprotect middle back to RW rc=%d errno=%d\n", r, r ? errno : 0);
    int v = -1; rd(base + 2 * MB + 0x20, &v);
    out("R T2 middle after decommit+commit reads %d (Linux: 0, fresh zero page)\n", v);
    out("R T2 fill2 faults=%d\n", fill("T2", base + 2 * MB, 2 * MB, 7));
    q = mmap(base + 16 * MB, 2 * MB, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS | MAP_FIXED, -1, 0);
    out("R T2 mmap FIXED RW over PROT_NONE part: %s\n", q == (void *)(base + 16 * MB) ? "ok" : "FAILED");
    out("R T2 fill3 faults=%d\n", fill("T2", base + 16 * MB, 2 * MB, 9));
    munmap(base, 1 * GB);
}

/* ---- T3: madvise ---- */
static void t3(void)
{
    unsigned char *base = rsv(64 * MB, MAP_NORESERVE);
    mprotect(base, 4 * MB, PROT_READ | PROT_WRITE);
    fill("T3", base, 4 * MB, 0x33);
    int r = madvise(base, 4 * MB, MADV_DONTNEED);
    int v = -1; rd(base + 0x20, &v);
    out("R T3 madvise DONTNEED rc=%d errno=%d, then read=%d (Linux: 0)\n", r, r ? errno : 0, v);
    out("R T3 rewrite faults=%d\n", fill("T3", base, 4 * MB, 0x44));
    r = madvise(base, 4 * MB, MADV_FREE);
    out("R T3 madvise FREE rc=%d errno=%d\n", r, r ? errno : 0);
    out("R T3 rewrite after FREE faults=%d\n", fill("T3", base, 4 * MB, 0x55));
    r = madvise(base, 4 * MB, MADV_DONTNEED);
    r |= mprotect(base, 4 * MB, PROT_NONE);
    out("R T3 DONTNEED+mprotect NONE rc=%d; write si_code=%d (Linux: 2)\n", r, wr(base + 0x20, 1));
    r = mprotect(base, 4 * MB, PROT_READ | PROT_WRITE);
    out("R T3 recommit rc=%d faults=%d\n", r, fill("T3", base, 4 * MB, 0x66));
    r = madvise(base + 60 * MB, 16 * MB, MADV_DONTNEED);
    out("R T3 madvise over the end of the mapping rc=%d errno=%d (Linux: -1 ENOMEM)\n", r, r ? errno : 0);
    munmap(base, 64 * MB);
}

/* ---- T4: reserve aligned to 64 KB with the over-allocate and trim trick ---- */
static unsigned char *aligned_reserve(size_t len)
{
    unsigned char *p = rsv(len + CHUNK, 0);
    if (p == MAP_FAILED) return 0;
    uintptr_t a = ((uintptr_t)p + CHUNK - 1) & ~(uintptr_t)(CHUNK - 1);
    if (a > (uintptr_t)p) munmap(p, a - (uintptr_t)p);
    size_t tail = ((uintptr_t)p + len + CHUNK) - (a + len);
    if (tail) munmap((void *)(a + len), tail);
    return (unsigned char *)a;
}
static void t4(void)
{
    int bad = 0;
    for (int i = 0; i < 200; i++) {
        unsigned char *a = aligned_reserve(1 * MB);
        if (!a) { out("R T4 reserve failed errno=%d at i=%d\n", errno, i); return; }
        if (mprotect(a, 1 * MB, PROT_READ | PROT_WRITE)) { out("R T4 mprotect failed errno=%d\n", errno); bad++; continue; }
        bad += fill("T4", a, 1 * MB, 0x11);
        if (i % 2) munmap(a, 1 * MB);
    }
    out("R T4 200 aligned reserves, commit, write: faults=%d\n", bad);
}

/* ---- T5: threads; 4 threads own interleaved 64 KB chunks of one reservation ---- */
static unsigned char *g_base;
static volatile int g_bad[8];
static volatile int g_first[8];
#define NTH 4
#define NCH 256
#define ITER 3000
static void *t5_thread(void *arg)
{
    long id = (long)arg;
    unsigned seed = 1234 + id;
    for (int it = 0; it < ITER; it++) {
        int c = (rand_r(&seed) % (NCH / NTH)) * NTH + id;
        unsigned char *p = g_base + (size_t)c * CHUNK;
        if (mprotect(p, CHUNK, PROT_READ | PROT_WRITE)) { g_bad[id]++; if (!g_first[id]) { g_first[id] = 1; out("R T5 thread %ld mprotect errno=%d\n", id, errno); } continue; }
        int code = wr(p + 0x20, (unsigned char)id + 1);
        if (code) {
            g_bad[id]++;
            if (!g_first[id]) { g_first[id] = 1; out("R T5 thread %ld FAULT write at %p (chunk %d base+0x20) si_code=%d it=%d\n", id, (void *)(p + 0x20), c, code, it); }
            continue;
        }
        if (fill("T5q", p, CHUNK, (unsigned char)id + 1)) g_bad[id]++;
        if (it & 1) {
            if (it & 2) mmap(p, CHUNK, PROT_NONE, MAP_PRIVATE | MAP_ANONYMOUS | MAP_FIXED | MAP_NORESERVE, -1, 0);
            else { madvise(p, CHUNK, MADV_DONTNEED); mprotect(p, CHUNK, PROT_NONE); }
        }
    }
    return 0;
}
static void t5(void)
{
    g_base = rsv((size_t)NCH * CHUNK + 4 * GB, MAP_NORESERVE);
    pthread_t th[NTH];
    for (long i = 0; i < NTH; i++) pthread_create(&th[i], 0, t5_thread, (void *)i);
    for (int i = 0; i < NTH; i++) pthread_join(th[i], 0);
    int tot = 0;
    for (int i = 0; i < NTH; i++) tot += g_bad[i];
    out("R T5 4 threads x %d commits on interleaved 64KB chunks of one reservation: faults/errors=%d\n", ITER, tot);
    munmap(g_base, (size_t)NCH * CHUNK + 4 * GB);
}

/* ---- T6: threads each reserve/trim/commit/write/unmap their own ranges; overlap is detected ---- */
static volatile int g6_bad[8];
static volatile int g6_first[8];
static void *t6_thread(void *arg)
{
    long id = (long)arg;
    for (int it = 0; it < 1500; it++) {
        unsigned char *a = aligned_reserve(256 * KB);
        if (!a) { g6_bad[id]++; continue; }
        if (mprotect(a, 256 * KB, PROT_READ | PROT_WRITE)) { g6_bad[id]++; if (!g6_first[id]) { g6_first[id] = 1; out("R T6 thread %ld mprotect errno=%d\n", id, errno); } munmap(a, 256 * KB); continue; }
        int code = wr(a + 0x20, (unsigned char)(id + 1));
        if (code) {
            g6_bad[id]++;
            if (!g6_first[id]) { g6_first[id] = 1; out("R T6 thread %ld FAULT at %p (base+0x20) si_code=%d it=%d\n", id, (void *)(a + 0x20), code, it); }
            munmap(a, 256 * KB);
            continue;
        }
        for (size_t o = 0; o < 256 * KB; o += 4096) a[o ? o : 0x20] = (unsigned char)(id + 1);
        sched_yield();
        for (size_t o = 0; o < 256 * KB; o += 4096)
            if (a[o ? o : 0x20] != (unsigned char)(id + 1)) { g6_bad[id]++; if (!g6_first[id]) { g6_first[id] = 1; out("R T6 thread %ld OVERLAP: byte changed by another thread at %p\n", id, (void *)(a + o)); } break; }
        munmap(a, 256 * KB);
    }
    return 0;
}
static void t6(void)
{
    pthread_t th[NTH];
    for (long i = 0; i < NTH; i++) pthread_create(&th[i], 0, t6_thread, (void *)i);
    for (int i = 0; i < NTH; i++) pthread_join(th[i], 0);
    int tot = 0;
    for (int i = 0; i < NTH; i++) tot += g6_bad[i];
    out("R T6 4 threads x 1500 reserve+trim+commit+write+munmap: faults/errors/overlaps=%d\n", tot);
}

/* ---- T7: memfd_create and two mappings of different protection (W^X double mapping) ---- */
static void t7(void)
{
    int fd = syscall(SYS_memfd_create, "doublemap", 0);
    if (fd < 0) { out("R T7 memfd_create FAILED errno=%d (%s)\n", errno, strerror(errno)); return; }
    int r = ftruncate(fd, 1 * MB);
    out("R T7 memfd_create fd=%d ftruncate rc=%d errno=%d\n", fd, r, r ? errno : 0);
    unsigned char *rw = mmap(0, 1 * MB, PROT_READ | PROT_WRITE, MAP_SHARED, fd, 0);
    unsigned char *rx = mmap(0, 1 * MB, PROT_READ | PROT_EXEC, MAP_SHARED, fd, 0);
    out("R T7 mmap RW shared %s, mmap RX shared %s\n", rw == MAP_FAILED ? "FAILED" : "ok", rx == MAP_FAILED ? "FAILED" : "ok");
    if (rw == MAP_FAILED || rx == MAP_FAILED) { out("R T7 errno=%d\n", errno); return; }
    out("R T7 write through RW: si_code=%d\n", wr(rw + 0x20, 0x77));
    int v = -1; rd(rx + 0x20, &v);
    out("R T7 read through the other mapping: %d (want 119)\n", v);
    out("R T7 write through RX mapping: si_code=%d (Linux: 2)\n", wr(rx + 0x20, 1));
}

/* ---- T8: hints, MAP_FIXED_NOREPLACE, mprotect over a gap ---- */
static void t8(void)
{
    void *hint = (void *)0x2a0000000UL;
    void *p = mmap(hint, 1 * MB, PROT_NONE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
    out("R T8 mmap with free hint %p returned %p (%s)\n", hint, p, p == hint ? "honoured" : "NOT honoured");
    void *q = mmap(p, 1 * MB, PROT_NONE, MAP_PRIVATE | MAP_ANONYMOUS | MAP_FIXED_NOREPLACE, -1, 0);
    out("R T8 MAP_FIXED_NOREPLACE over mapped: %s errno=%d (Linux: EEXIST 17)\n", q == MAP_FAILED ? "failed" : "succeeded", q == MAP_FAILED ? errno : 0);
    unsigned char *a = rsv(3 * 65536, 0);
    munmap(a + 65536, 65536);
    int r = mprotect(a, 3 * 65536, PROT_READ | PROT_WRITE);
    out("R T8 mprotect over a range with a hole rc=%d errno=%d (Linux: -1 ENOMEM)\n", r, r ? errno : 0);
    out("R T8 first part after that mprotect: write si_code=%d (Linux: 0, it changed the part before the hole)\n", wr(a + 0x20, 1));
}


/* ---- T9: big committed range (huge-page windows), then a hole in the middle, neighbours must keep their data ---- */
static unsigned char *aligned_to(size_t len, size_t align)
{
    unsigned char *p = rsv(len + align, MAP_NORESERVE);
    if (p == MAP_FAILED) return 0;
    uintptr_t a = ((uintptr_t)p + align - 1) & ~(uintptr_t)(align - 1);
    if (a > (uintptr_t)p) munmap(p, a - (uintptr_t)p);
    size_t tail = ((uintptr_t)p + len + align) - (a + len);
    if (tail) munmap((void *)(a + len), tail);
    return (unsigned char *)a;
}
static int check_pages(unsigned char *p, size_t len, size_t skip_off, size_t skip_len, const char *what)
{
    int bad = 0;
    for (size_t o = 0; o < len; o += 4096) {
        if (o >= skip_off && o < skip_off + skip_len) continue;
        int v = -1;
        int c = rd(p + o, &v);
        if (c || v != (int)((o >> 12) & 0xff)) {
            if (!bad) out("R T9 %s: page at +0x%zx lost its data: code=%d got=%d want=%d\n", what, o, c, v, (int)((o >> 12) & 0xff));
            bad++;
        }
    }
    return bad;
}
static void t9_one(size_t align, const char *label)
{
    size_t len = 32 * MB, hole = 3 * MB + 64 * KB, hl = 64 * KB;
    const char *names[] = {"mmap FIXED NONE", "madvise DONTNEED + mprotect NONE", "mprotect NONE only", "munmap + mmap FIXED RW", "madvise DONTNEED only"};
    for (int m = 0; m < 5; m++) {
        unsigned char *p = aligned_to(len, align);
        if (!p) { out("R T9 %s no range\n", label); return; }
        mprotect(p, len, PROT_READ | PROT_WRITE);
        for (size_t o = 0; o < len; o += 4096) p[o] = (unsigned char)((o >> 12) & 0xff);
        int c = 0;
        switch (m) {
        case 0: mmap(p + hole, hl, PROT_NONE, MAP_PRIVATE | MAP_ANONYMOUS | MAP_FIXED | MAP_NORESERVE, -1, 0); break;
        case 1: madvise(p + hole, hl, MADV_DONTNEED); mprotect(p + hole, hl, PROT_NONE); break;
        case 2: mprotect(p + hole, hl, PROT_NONE); break;
        case 3: munmap(p + hole, hl); mmap(p + hole, hl, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS | MAP_FIXED, -1, 0); break;
        case 4: madvise(p + hole, hl, MADV_DONTNEED); break;
        }
        int bad = check_pages(p, len, hole, hl, names[m]);
        int hc = (m == 3 || m == 4) ? 0 : wr(p + hole + 0x20, 1);
        int v = -1;
        if (m == 3 || m == 4) rd(p + hole + 0x20, &v);
        mprotect(p + hole, hl, PROT_READ | PROT_WRITE);
        int v2 = -1; rd(p + hole + 0x20, &v2);
        c = fill("T9", p + hole, hl, 0x42);
        out("R T9 %s base %p: %s: neighbour pages lost=%d, write into hole si_code=%d (Linux: %d), hole read=%d, after recommit read=%d (Linux: %d), refill faults=%d\n",
            label, (void *)p, names[m], bad, hc, (m == 2 || m == 1 || m == 0) ? 2 : 0, v, v2, m == 2 ? (int)(((hole >> 12) & 0xff)) : 0, c);
        munmap(p, len);
    }
}
static void t9(void)
{
    t9_one(4096, "4K-aligned");
    t9_one(2 * MB, "2MB-aligned");
    t9_one(1 * GB, "1GB-aligned");
}

/* ---- T10: threads first-touch the same fresh pages together, a churn thread splits other mappings ---- */
static pthread_barrier_t g10_bar;
static volatile int g10_stop;
static unsigned char *g10_p;
static volatile int g10_bad[8], g10_first[8];
static void *t10_toucher(void *arg)
{
    long id = (long)arg;
    for (int round = 0; round < 300; round++) {
        pthread_barrier_wait(&g10_bar);
        for (int pg = 0; pg < 512; pg++) { /* 2 MB, the same pages for every thread */
            int code = wr(g10_p + (size_t)pg * 4096 + 0x20 + id * 8, (unsigned char)(id + 1));
            if (code) { g10_bad[id]++; if (!g10_first[id]) { g10_first[id] = 1; out("R T10 thread %ld FAULT si_code=%d at page %d round %d\n", id, code, pg, round); } }
        }
        pthread_barrier_wait(&g10_bar);
    }
    return 0;
}
static void *t10_churn(void *arg)
{
    (void)arg;
    unsigned char *r = rsv(256 * CHUNK, MAP_NORESERVE);
    unsigned seed = 77;
    while (!g10_stop) {
        int c = rand_r(&seed) % 256;
        mprotect(r + (size_t)c * CHUNK, CHUNK, PROT_READ | PROT_WRITE);
        r[(size_t)c * CHUNK + 0x20] = 1;
        if (c & 1) mprotect(r + (size_t)c * CHUNK, CHUNK, PROT_NONE);
        else mmap(r + (size_t)c * CHUNK, CHUNK, PROT_NONE, MAP_PRIVATE | MAP_ANONYMOUS | MAP_FIXED | MAP_NORESERVE, -1, 0);
    }
    return 0;
}
static void t10(void)
{
    pthread_t th[3], ch;
    g10_stop = 0;
    pthread_barrier_init(&g10_bar, 0, 4);
    for (long i = 0; i < 3; i++) pthread_create(&th[i], 0, t10_toucher, (void *)i);
    pthread_create(&ch, 0, t10_churn, 0);
    for (int round = 0; round < 300; round++) {
        g10_p = aligned_to(2 * MB, 2 * MB);
        mprotect(g10_p, 2 * MB, PROT_READ | PROT_WRITE);
        pthread_barrier_wait(&g10_bar);
        pthread_barrier_wait(&g10_bar);
        munmap(g10_p, 2 * MB);
    }
    g10_stop = 1;
    for (int i = 0; i < 3; i++) pthread_join(th[i], 0);
    pthread_join(ch, 0);
    int tot = 0;
    for (int i = 0; i < 3; i++) tot += g10_bad[i];
    out("R T10 3 threads first-touching the same 2MB fresh pages for 300 rounds, with a churn thread: faults=%d\n", tot);
}


/* ---- T11: commit with read+write+exec (PAGE_EXECUTE_READWRITE of the PAL), then copy 0x110 bytes into it with memcpy ---- */
static unsigned char g_src[0x110];
static void *(*volatile memcpy_ptr)(void *, const void *, size_t) = memcpy;
static void t11(void)
{
    for (unsigned i = 0; i < sizeof g_src; i++) g_src[i] = (unsigned char)i;
    size_t szs[] = {4096, 64 * KB, 1 * MB};
    int prots[] = {PROT_READ | PROT_WRITE | PROT_EXEC, PROT_READ | PROT_EXEC, PROT_READ | PROT_WRITE};
    const char *pn[] = {"RWX", "RX", "RW"};
    unsigned char *base = rsv(1 * GB, MAP_NORESERVE);
    if (base == MAP_FAILED) { out("R T11 reserve failed\n"); return; }
    size_t off = 0;
    for (int pi = 0; pi < 3; pi++)
        for (int si = 0; si < 3; si++) {
            unsigned char *c = base + off;
            off += 1 * MB;
            int r = mprotect(c, szs[si], prots[pi]);
            int code = -9;
            if (r == 0 && (prots[pi] & PROT_WRITE)) {
                sigjmp_buf jb;
                tjb = &jb;
                if (sigsetjmp(jb, 1)) { code = t_code ? t_code : -1; tjb = 0; }
                else { memcpy_ptr(c, g_src, sizeof g_src); tjb = 0; code = memcmp(c, g_src, sizeof g_src) ? -2 : 0; }
            }
            out("R T11 mprotect(%s, %zu) rc=%d errno=%d; memcpy(0x110) into it: %s (si_code=%d)\n", pn[pi], szs[si], r, r ? errno : 0, code == 0 ? "ok" : code == -9 ? "not tried" : "FAULT/mismatch", code);
        }
    /* reservation like the executable allocator: 1 GB at a hint just above what is mapped, then commit pieces of 64 KB with RWX */
    void *hint = (void *)(((uintptr_t)base + 4 * GB) & ~(uintptr_t)(1 * GB - 1));
    unsigned char *r2 = mmap(hint, 1 * GB, PROT_NONE, MAP_PRIVATE | MAP_ANONYMOUS | MAP_NORESERVE, -1, 0);
    out("R T11 1GB reserve at hint %p returned %p\n", hint, (void *)r2);
    int bad = 0;
    for (int i = 0; i < 64 && r2 != MAP_FAILED; i++) {
        unsigned char *c = r2 + (size_t)i * CHUNK;
        if (mprotect(c, CHUNK, PROT_READ | PROT_WRITE | PROT_EXEC)) { bad++; continue; }
        sigjmp_buf jb;
        tjb = &jb;
        if (sigsetjmp(jb, 1)) { bad++; out("R T11 chunk %d FAULT si_code=%d\n", i, (int)t_code); tjb = 0; continue; }
        memcpy_ptr(c, g_src, sizeof g_src);
        tjb = 0;
    }
    out("R T11 64 chunks of the 1GB hinted reservation committed RWX and written with memcpy: bad=%d\n", bad);
}

/* ---- B: scheduler calls ---- */
static void *sch_thread(void *arg)
{
    (void)arg;
    struct sched_param sp;
    int pol = -1;
    sp.sched_priority = -1;
    int rc = pthread_getschedparam(pthread_self(), &pol, &sp);
    out("R B thread: pthread_getschedparam rc=%d policy=%d prio=%d\n", rc, pol, sp.sched_priority);
    return 0;
}
static void tb(void)
{
    struct sched_param sp = {0};
    errno = 0;
    long r = syscall(SYS_sched_getparam, 0, &sp);
    out("R B raw sched_getparam(0) = %ld errno=%d (%s) prio=%d\n", r, r < 0 ? errno : 0, r < 0 ? strerror(errno) : "-", sp.sched_priority);
    errno = 0;
    r = syscall(SYS_sched_getscheduler, 0);
    out("R B raw sched_getscheduler(0) = %ld errno=%d (%s)\n", r, r < 0 ? errno : 0, r < 0 ? strerror(errno) : "-");
    errno = 0;
    r = syscall(SYS_sched_getparam, (long)syscall(SYS_gettid), &sp);
    out("R B raw sched_getparam(gettid) = %ld errno=%d (%s)\n", r, r < 0 ? errno : 0, r < 0 ? strerror(errno) : "-");
    errno = 0;
    r = syscall(SYS_sched_getscheduler, (long)syscall(SYS_gettid));
    out("R B raw sched_getscheduler(gettid) = %ld errno=%d (%s)\n", r, r < 0 ? errno : 0, r < 0 ? strerror(errno) : "-");
    errno = 0;
    r = sched_get_priority_max(SCHED_OTHER);
    out("R B sched_get_priority_max(OTHER) = %ld errno=%d\n", r, errno);
    errno = 0;
    r = sched_get_priority_min(SCHED_OTHER);
    out("R B sched_get_priority_min(OTHER) = %ld errno=%d\n", r, errno);
    errno = 0;
    r = syscall(SYS_sched_setscheduler, 0, SCHED_OTHER, &sp);
    out("R B raw sched_setscheduler(0, OTHER) = %ld errno=%d\n", r, r < 0 ? errno : 0);
    errno = 0;
    r = syscall(SYS_sched_setparam, 0, &sp);
    out("R B raw sched_setparam(0) = %ld errno=%d (%s)\n", r, r < 0 ? errno : 0, r < 0 ? strerror(errno) : "-");
    int pol = -1;
    sp.sched_priority = -1;
    int rc = pthread_getschedparam(pthread_self(), &pol, &sp);
    out("R B main: pthread_getschedparam rc=%d policy=%d prio=%d\n", rc, pol, sp.sched_priority);
    rc = pthread_setschedparam(pthread_self(), SCHED_OTHER, &sp);
    out("R B pthread_setschedparam(OTHER, 0) rc=%d\n", rc);
    pthread_t th;
    pthread_create(&th, 0, sch_thread, 0);
    pthread_join(th, 0);
    errno = 0;
    r = syscall(SYS_getpriority, 0, 0);
    out("R B raw getpriority = %ld errno=%d\n", r, errno);
    errno = 0;
    r = syscall(SYS_sched_rr_get_interval, 0, &sp);
    out("R B raw sched_rr_get_interval = %ld errno=%d\n", r, r < 0 ? errno : 0);
}

int main(int argc, char **argv)
{
    struct sigaction sa;
    memset(&sa, 0, sizeof sa);
    sa.sa_sigaction = on_segv;
    sa.sa_flags = SA_SIGINFO | SA_NODEFER;
    sigaction(SIGSEGV, &sa, 0);
    out("R start pid=%d argc=%d\n", (int)getpid(), argc);
    (void)argv;
    tb();
    t1(8 * GB);
    t1(64 * GB);
    t1(256 * GB);
    t2();
    t3();
    t4();
    t7();
    t8();
    t11();
    t9();
    t10();
    t5();
    t6();
    out("R end\n");
    return 0;
}
