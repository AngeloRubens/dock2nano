// clr-hint.c: mmap with a page hint and a length that does not fit the address space (what the CLR does at start).
// Build: gcc -O1 -static -o clr-hint clr-hint.c
// Linux: mmap with length > TASK_SIZE fails with ENOMEM, the hint is only a hint (T5 maps elsewhere). A fault is caught with a
// SIGSEGV handler (siglongjmp) and printed with si_code (1 = SEGV_MAPERR, 2 = SEGV_ACCERR) and si_addr.
// Usage: clr-hint [case 1..6] (no argument: all cases in order; a kernel halt then hides the later ones).
// Output: one line "T<n> <what>: PASS|FAIL (detail)"; exit code 1 if any FAIL.
#define _GNU_SOURCE
#include <errno.h>
#include <setjmp.h>
#include <signal.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <unistd.h>

static sigjmp_buf jb;
static volatile int fault_code;
static volatile void *fault_addr;

static void on_segv(int sig, siginfo_t *si, void *uc)
{
    (void)sig; (void)uc;
    fault_code = si->si_code;
    fault_addr = si->si_addr;
    siglongjmp(jb, 1);
}

static int fails;

// mprotect(addr+off, 4096, RWX), then a write at addr+off+0x20 even if mprotect failed; returns 0 if both work
static int touch(char *addr, size_t off, char *out, size_t n)
{
    char *p = addr + off;
    int r = mprotect(p, 4096, PROT_READ | PROT_WRITE | PROT_EXEC);
    int e = errno, bad = r;
    int len = snprintf(out, n, "mprotect(%p,4096,RWX)=%d", (void *)p, r);
    if (r) len += snprintf(out + len, n - len, " errno=%d %s", e, strerror(e));
    if (sigsetjmp(jb, 1) == 0) {
        *(volatile char *)(p + 0x20) = 1;
        snprintf(out + len, n - len, " write(%p)=ok", (void *)(p + 0x20));
    } else {
        bad = 1;
        snprintf(out + len, n - len, " write(%p) SIGSEGV si_code=%d(%s) si_addr=%p", (void *)(p + 0x20), fault_code,
                 fault_code == 1 ? "SEGV_MAPERR" : fault_code == 2 ? "SEGV_ACCERR" : "?", (void *)fault_addr);
    }
    return bad ? -1 : 0;
}

// end of the user address space: 47 bits (0x800000000000) on x86_64, 48 bits on aarch64
#ifdef __aarch64__
#define USER_END (1ull << 48)
#else
#define USER_END (1ull << 47)
#endif

enum { MUST_FAIL, MUST_WORK };

// MUST_FAIL: Linux refuses the mapping with errno ENOMEM. MUST_WORK: it succeeds, the mapping ends at or below
// USER_END (0x800000000000, or 0x1000000000000 on aarch64) and mprotect plus a write on the first and the last page work.
static void test(int n, const char *what, uintptr_t hint, uint64_t len, int mode)
{
    char d[768], t[384], t2[384];
    errno = 0;
    char *a = mmap((void *)hint, (size_t)len, PROT_NONE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
    int e = errno, ok;
    if (a == MAP_FAILED) {
        snprintf(d, sizeof d, "mmap(%#lx,%#lx)=MAP_FAILED errno=%d %s", (unsigned long)hint, (unsigned long)len, e, strerror(e));
        ok = mode == MUST_FAIL && e == ENOMEM;
    } else if (mode == MUST_FAIL) {
        touch(a, 0x2b000, t, sizeof t);
        snprintf(d, sizeof d, "mmap(%#lx,%#lx)=%p; %s", (unsigned long)hint, (unsigned long)len, (void *)a, t);
        ok = 0;
    } else {
        int r = touch(a, 0, t, sizeof t);
        int r2 = touch(a, (size_t)len - 4096, t2, sizeof t2);
        int over = len > USER_END - (uintptr_t)a;
        snprintf(d, sizeof d, "mmap(%#lx,%#lx)=%p; first: %s; last: %s%s", (unsigned long)hint, (unsigned long)len,
                 (void *)a, t, t2, over ? "; end beyond the user space" : "");
        ok = !r && !r2 && !over;
    }
    printf("T%d %s: %s (%s)\n", n, what, ok ? "PASS" : "FAIL", d);
    fflush(stdout);
    if (!ok) fails++;
}

static void run(int n)
{
    switch (n) {
    case 1: test(1, "aligned hint, len 0xFFFFFFFF99999999", 0x103305000UL, 0xFFFFFFFF99999999ULL, MUST_FAIL); break;
    case 2: test(2, "unaligned hint, len 0xFFFFFFFF99999999", 0x2886e4667UL, 0xFFFFFFFF99999999ULL, MUST_FAIL); break;
    case 3: test(3, "aligned hint, len 0xFFFFFFFFFFFFF000", 0x103305000UL, 0xFFFFFFFFFFFFF000ULL, MUST_FAIL); break;
    case 4: test(4, "aligned hint, len 0x8000000000001000", 0x103305000UL, 0x8000000000001000ULL, MUST_FAIL); break;
    case 5: test(5, "hint USER_END-0x10000, len 0x10000000 (hint+len beyond the user space, hint ignored)", (uintptr_t)(USER_END - 0x10000), 0x10000000ULL, MUST_WORK); break;
    case 6: test(6, "control: aligned hint, len 1 MB", 0x103305000UL, 0x100000ULL, MUST_WORK); break;
    }
}

int main(int argc, char **argv)
{
    struct sigaction sa;
    memset(&sa, 0, sizeof sa);
    sa.sa_sigaction = on_segv;
    sa.sa_flags = SA_SIGINFO | SA_NODEFER;
    sigaction(SIGSEGV, &sa, NULL);
    setvbuf(stdout, NULL, _IOLBF, 0);

    if (argc > 1) run(atoi(argv[1]));
    else for (int n = 1; n <= 6; n++) run(n);
    printf("exit=%d\n", fails ? 1 : 0);
    return fails ? 1 : 0;
}
