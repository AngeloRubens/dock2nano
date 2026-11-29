nanos: the signal 11 of the .NET runtime and the "pthread_getschedparam failed: 1" of abseil

Status of this text: what was read (nanos source, console logs, disassembly) and what was run (the repro program, in CI on the fork). Where something was not measured it says so. Written 2026-11-29. Nothing here was posted to nanovms.

Runs (all in AngeloRubens/dock2nano, branch check/clr, repro program scripts/repro/clr-mmap.c, workflows clr-repro and clr-libs):
- 46243355493: first run, failed before nanos (go build of ops with the newest Go); the native run on the runner is in it.
- 46243729602: repro v1, native, nanos smp 1, nanos smp 2 (all green).
- 46244178384: repro v2 (huge-page windows, concurrent first touch), native, nanos smp 1, smp 2, smp 2 with transparent_hugepage never.
- 46244576921: clr-libs, failed (docker cp did not follow a link).
- 46244648366: clr-libs, read the libraries of the aspnet:11.0 image of the aspnet rows.
- 46244934660: repro v3 (commit with exec, memcpy of 0x110 bytes), native, nanos smp 1, smp 2.
Six CI attempts in all. The kernel of the nanos runs is the nightly of 2026-11-29 02:18 UTC (kernel.img 1806896 bytes, from the log); ops from source at 2177c549 (the pinned commit of the top30 workflow); qemu through the wrapper that adds accel=kvm and -cpu host (the wrapper log line "qemu -machine q35,accel=kvm" is in run 46243729602). The nanos source read is master 88bc9c3deb73f6895b99fb70b6ec263768375017 (2026-11-28 19:11 UTC); that the nightly of 2026-11-29 contains it was not checked, and the rows of the earlier runs used the nightly of their own day.

PART B FIRST (it is closed): pthread_getschedparam failed: 1

Measured (run 46243729602, nanos smp 1 and smp 2, same lines in 46244178384 and 46244934660):
  raw sched_getparam(0) = -1 errno=38 (Function not implemented)
  raw sched_getscheduler(0) = -1 errno=38 (Function not implemented)
  raw sched_getparam(gettid) = -1 errno=38, raw sched_getscheduler(gettid) = -1 errno=38
  raw sched_setparam(0) = -1 errno=38
  raw sched_setscheduler(0, OTHER) = 0, sched_get_priority_max/min(OTHER) = 0 (these three are registered as "ignore", they return 0)
  raw getpriority = -1 errno=38, raw sched_rr_get_interval = -1 errno=38
  main: pthread_getschedparam rc=1 policy=-1 prio=-1
  thread (created with pthread_create): pthread_getschedparam rc=0 policy=0 prio=-1
Same program on the runner (Linux 7.0.0-1018-aws): every one of these returns 0 and pthread_getschedparam rc=0 policy=0 prio=0.
So errno 1 (EPERM) is not what the kernel returns. The kernel returns ENOSYS (38). glibc pthread_getschedparam returns the number 1 (not an errno) when its internal sched_getparam or sched_getscheduler fails; abseil prints that return value, so "failed: 1" is "the syscall is not implemented", not "not permitted". That glibc returns 1 in this case is from my memory of the glibc source (nptl/pthread_getschedparam.c); it was not read in this session, but the measured rc=1 together with errno=38 of the raw calls agrees with it. Why the created thread gets rc=0: not determined (glibc probably takes the policy and priority from the attributes it already holds for a new thread; not read).
Source (master 88bc9c3): src/unix/syscall.c lines 2455-2457 register sched_get_priority_min, sched_get_priority_max and sched_setscheduler with syscall_ignore (returns 0, line 2146). sched_getparam, sched_setparam, sched_getscheduler, sched_rr_get_interval, getpriority are not registered; an unregistered syscall returns -ENOSYS (syscall_handler sets set_syscall_return(t, -ENOSYS) at line 2539 before the lookup).
Consequence: the message is printed, then the program goes on (the rows that print it and work: dashy, directus, homepage, http-echo, verdaccio, per the consoles; whether it plays a part in the Node native module failure of reactive-resume was not measured). A fix would be in nanos: register sched_getscheduler (return 0, SCHED_OTHER) and sched_getparam (store priority 0 in the struct and return 0). Not tested: no kernel with such a change was built.

PART A: the signal 11 of .NET

A.1 What the consoles say (49 consoles with "signal 11", all from the scratchpad of the earlier runs: dirs a5, x1, art, art2, art-x2, hr, hr/art, hr/art2, t33/art; 36 + 7 aspnet consoles and 6 btcpay consoles)
Line per console (dir/row/try, fault address, rip, rax, rdi, rbx, rdx, the first three entries of "frame trace", and the libcoreclr base worked out from the frames where the image is the aspnet 11 one):
  a5/aspnet-allof-a/try2 fault=0x115bd0020 rip=0x1cb10af6bf7(bf7) rax=0x115bd0000 rdi=0x115bd0020 rbx=0x110 rdx=0x115bd0090 frames=114ffb682,114ffb3de,114ffb344 libcoreclr_base=114ba3000
  a5/btcpay-allof/try1 fault=0x101dd0020 rip=0x112cb6f37(f37) rax=0x101dd0000 rdi=0x101dd0020 rbx=0x110 rdx=0x101dd0090 frames=1013c23f9,1013c1f52,1013c1e16 libcoreclr_base=
  a5/btcpay-allof/try2 fault=0x1017d0020 rip=0x119f9ef37(f37) rax=0x1017d0000 rdi=0x1017d0020 rbx=0x110 rdx=0x1017d0090 frames=100dba3f9,100db9f52,100db9e16 libcoreclr_base=
  a5/btcpay-allof/try3 fault=0x1047f0020 rip=0x30d468f37(f37) rax=0x1047f0000 rdi=0x1047f0020 rbx=0x110 rdx=0x1047f0090 frames=103df03f9,103deff52,103defe16 libcoreclr_base=
  art-x2/aspnet-ctl/try1 fault=0x101270020 rip=0x1284d7bf7(bf7) rax=0x101270000 rdi=0x101270020 rbx=0x110 rdx=0x101270090 frames=1006b2682,1006b23de,1006b2344 libcoreclr_base=10025a000
  art-x2/aspnet-ctl/try2 fault=0x104210020 rip=0x86e6e9bf7(bf7) rax=0x104210000 rdi=0x104210020 rbx=0x110 rdx=0x104210090 frames=10362c682,10362c3de,10362c344 libcoreclr_base=1031d4000
  art-x2/aspnet-ctl/try3 fault=0x101240020 rip=0x112c99bf7(bf7) rax=0x101240000 rdi=0x101240020 rbx=0x110 rdx=0x101240090 frames=100670682,1006703de,100670344 libcoreclr_base=100218000
  art-x2/aspnet-hn-a/try1 fault=0x12ac00020 rip=0x1ff07308bf7(bf7) rax=0x12ac00000 rdi=0x12ac00020 rbx=0x110 rdx=0x12ac00090 frames=12a03d682,12a03d3de,12a03d344 libcoreclr_base=129be5000
  art-x2/aspnet-hn-b/try1 fault=0x1018c0020 rip=0x7fae376bf7(bf7) rax=0x1018c0000 rdi=0x1018c0020 rbx=0x110 rdx=0x1018c0090 frames=100cf5682,100cf53de,100cf5344 libcoreclr_base=10089d000
  art-x2/aspnet-hn-b/try2 fault=0x101780020 rip=0x13ba4cbf7(bf7) rax=0x101780000 rdi=0x101780020 rbx=0x110 rdx=0x101780090 frames=100bb7682,100bb73de,100bb7344 libcoreclr_base=10075f000
  art-x2/aspnet-hn-b/try3 fault=0x10a230020 rip=0x1284d5bf7(bf7) rax=0x10a230000 rdi=0x10a230020 rbx=0x110 rdx=0x10a230090 frames=109660682,1096603de,109660344 libcoreclr_base=109208000
  art-x2/aspnet-hn-c/try1 fault=0x101280020 rip=0x6a6ed04bf7(bf7) rax=0x101280000 rdi=0x101280020 rbx=0x110 rdx=0x101280090 frames=1006d0682,1006d03de,1006d0344 libcoreclr_base=100278000
  art-x2/aspnet-hn-c/try3 fault=0x114290020 rip=0x5f982abf7(bf7) rax=0x114290000 rdi=0x114290020 rbx=0x110 rdx=0x114290090 frames=1136c1682,1136c13de,1136c1344 libcoreclr_base=113269000
  art/aspnet-dll-b/try1 fault=0x1012c0020 rip=0xb890b4bf7(bf7) rax=0x1012c0000 rdi=0x1012c0020 rbx=0x110 rdx=0x1012c0090 frames=1006ec682,1006ec3de,1006ec344 libcoreclr_base=100294000
  art/aspnet-dll-b/try2 fault=0x1012e0020 rip=0x2d5fe2bf7(bf7) rax=0x1012e0000 rdi=0x1012e0020 rbx=0x110 rdx=0x1012e0090 frames=100720682,1007203de,100720344 libcoreclr_base=1002c8000
  art/aspnet-dll-b/try3 fault=0x101df0020 rip=0x3dad6bbf7(bf7) rax=0x101df0000 rdi=0x101df0020 rbx=0x110 rdx=0x101df0090 frames=10120a682,10120a3de,10120a344 libcoreclr_base=100db2000
  art/aspnet-dll-c/try1 fault=0x1017c0020 rip=0x13d135bf7(bf7) rax=0x1017c0000 rdi=0x1017c0020 rbx=0x110 rdx=0x1017c0090 frames=100beb682,100beb3de,100beb344 libcoreclr_base=100793000
  art/aspnet-fw-a/try1 fault=0x101170020 rip=0x2932e0bf7(bf7) rax=0x101170000 rdi=0x101170020 rbx=0x110 rdx=0x101170090 frames=1005c7682,1005c73de,1005c7344 libcoreclr_base=10016f000
  art2/aspnet-dll-c/try1 fault=0x10a830020 rip=0x12500cc4bf7(bf7) rax=0x10a830000 rdi=0x10a830020 rbx=0x110 rdx=0x10a830090 frames=109c62682,109c623de,109c62344 libcoreclr_base=10980a000
  art2/aspnet-dll-c/try2 fault=0x101390020 rip=0x11ef47bf7(bf7) rax=0x101390000 rdi=0x101390020 rbx=0x110 rdx=0x101390090 frames=1007cf682,1007cf3de,1007cf344 libcoreclr_base=100377000
  art2/aspnet-dll-c/try3 fault=0x105de0020 rip=0x37a2edb4bf7(bf7) rax=0x105de0000 rdi=0x105de0020 rbx=0x110 rdx=0x105de0090 frames=105232682,1052323de,105232344 libcoreclr_base=104dda000
  art2/aspnet-fw-a/try1 fault=0x15e620020 rip=0x36ec058687(687) rax=0x15e620000 rdi=0x15e620020 rbx=0x110 rdx=0x15e620090 frames=15da4b682,15da4b3de,15da4b344 libcoreclr_base=15d5f3000
  art2/aspnet-fw-a/try2 fault=0x105430020 rip=0x1c3367687(687) rax=0x105430000 rdi=0x105430020 rbx=0x110 rdx=0x105430090 frames=10484b682,10484b3de,10484b344 libcoreclr_base=1043f3000
  art2/aspnet-fw-a/try3 fault=0x101730020 rip=0x10e257687(687) rax=0x101730000 rdi=0x101730020 rbx=0x110 rdx=0x101730090 frames=100b58682,100b583de,100b58344 libcoreclr_base=100700000
  hr/art/aspnet-hn-a/try2 fault=0x101480020 rip=0x91ac24bf7(bf7) rax=0x101480000 rdi=0x101480020 rbx=0x110 rdx=0x101480090 frames=1008bc682,1008bc3de,1008bc344 libcoreclr_base=100464000
  hr/art/aspnet-hn-a/try3 fault=0x101040020 rip=0x153af1abf7(bf7) rax=0x101040000 rdi=0x101040020 rbx=0x110 rdx=0x101040090 frames=100493682,1004933de,100493344 libcoreclr_base=10003b000
  hr/art/aspnet-hn-c/try1 fault=0x143ec0020 rip=0x11ad8aebf7(bf7) rax=0x143ec0000 rdi=0x143ec0020 rbx=0x110 rdx=0x143ec0090 frames=1432d5682,1432d53de,1432d5344 libcoreclr_base=142e7d000
  hr/art/aspnet-hn-c/try2 fault=0x101510020 rip=0x4360afbf7(bf7) rax=0x101510000 rdi=0x101510020 rbx=0x110 rdx=0x101510090 frames=100960682,1009603de,100960344 libcoreclr_base=100508000
  hr/art/aspnet-hn-c/try3 fault=0x115070020 rip=0xc51ddfbf7(bf7) rax=0x115070000 rdi=0x115070020 rbx=0x110 rdx=0x115070090 frames=1144b3682,1144b33de,1144b3344 libcoreclr_base=11405b000
  hr/art2/aspnet-gc-a/try1 fault=0x101900020 rip=0x34aa80bf7(bf7) rax=0x101900000 rdi=0x101900020 rbx=0x110 rdx=0x101900090 frames=100d39682,100d393de,100d39344 libcoreclr_base=1008e1000
  hr/art2/aspnet-gc-b/try1 fault=0x105e40020 rip=0x7fd14cbf7(bf7) rax=0x105e40000 rdi=0x105e40020 rbx=0x110 rdx=0x105e40090 frames=105267682,1052673de,105267344 libcoreclr_base=104e0f000
  hr/art2/aspnet-gc-b/try2 fault=0x101870020 rip=0x42b9d1bf7(bf7) rax=0x101870000 rdi=0x101870020 rbx=0x110 rdx=0x101870090 frames=100caf682,100caf3de,100caf344 libcoreclr_base=100857000
  hr/art2/aspnet-gc-b/try3 fault=0x10d760020 rip=0x1db4532bf7(bf7) rax=0x10d760000 rdi=0x10d760020 rbx=0x110 rdx=0x10d760090 frames=10cba0682,10cba03de,10cba0344 libcoreclr_base=10c748000
  hr/art2/aspnet-sys-a/try1 fault=0x101200020 rip=0x3f7eacbf7(bf7) rax=0x101200000 rdi=0x101200020 rbx=0x110 rdx=0x101200090 frames=100629682,1006293de,100629344 libcoreclr_base=1001d1000
  hr/art2/aspnet-sys-a/try2 fault=0x1046e0020 rip=0x295fb8abf7(bf7) rax=0x1046e0000 rdi=0x1046e0020 rbx=0x110 rdx=0x1046e0090 frames=103afc682,103afc3de,103afc344 libcoreclr_base=1036a4000
  hr/art2/aspnet-sys-a/try3 fault=0x101680020 rip=0x70e47a5bf7(bf7) rax=0x101680000 rdi=0x101680020 rbx=0x110 rdx=0x101680090 frames=100ac1682,100ac13de,100ac1344 libcoreclr_base=100669000
  hr/art2/aspnet-sys-b/try1 fault=0x114670020 rip=0x33c67dbf7(bf7) rax=0x114670000 rdi=0x114670020 rbx=0x110 rdx=0x114670090 frames=113a97682,113a973de,113a97344 libcoreclr_base=11363f000
  hr/art2/aspnet-sys-b/try2 fault=0x12c6e0020 rip=0x4a3b6c8bf7(bf7) rax=0x12c6e0000 rdi=0x12c6e0020 rbx=0x110 rdx=0x12c6e0090 frames=12bb24682,12bb243de,12bb24344 libcoreclr_base=12b6cc000
  hr/art2/aspnet-sys-b/try3 fault=0x10bf90020 rip=0x10c61b0bf7(bf7) rax=0x10bf90000 rdi=0x10bf90020 rbx=0x110 rdx=0x10bf90090 frames=10b3b1682,10b3b13de,10b3b1344 libcoreclr_base=10af59000
  t33/art/aspnetapp/try1 fault=0x101050020 rip=0x21ce64687(687) rax=0x101050000 rdi=0x101050020 rbx=0x110 rdx=0x101050090 frames=100499682,1004993de,100499344 libcoreclr_base=100041000
  t33/art/btcpay/try1 fault=0x1059a0020 rip=0x54eccff37(f37) rax=0x1059a0000 rdi=0x1059a0020 rbx=0x110 rdx=0x1059a0090 frames=104f773f9,104f76f52,104f76e16 libcoreclr_base=
  t33/art/btcpay/try2 fault=0x1125d0020 rip=0xa57dc4f37(f37) rax=0x1125d0000 rdi=0x1125d0020 rbx=0x110 rdx=0x1125d0090 frames=111b8d3f9,111b8cf52,111b8ce16 libcoreclr_base=
  t33/art/btcpay/try3 fault=0x101360020 rip=0x1001d4f37(f37) rax=0x101360000 rdi=0x101360020 rbx=0x110 rdx=0x101360090 frames=1009533f9,100952f52,100952e16 libcoreclr_base=
  x1/aspnet-dll-c/try1 fault=0x10a830020 rip=0x12500cc4bf7(bf7) rax=0x10a830000 rdi=0x10a830020 rbx=0x110 rdx=0x10a830090 frames=109c62682,109c623de,109c62344 libcoreclr_base=10980a000
  x1/aspnet-dll-c/try2 fault=0x101390020 rip=0x11ef47bf7(bf7) rax=0x101390000 rdi=0x101390020 rbx=0x110 rdx=0x101390090 frames=1007cf682,1007cf3de,1007cf344 libcoreclr_base=100377000
  x1/aspnet-dll-c/try3 fault=0x105de0020 rip=0x37a2edb4bf7(bf7) rax=0x105de0000 rdi=0x105de0020 rbx=0x110 rdx=0x105de0090 frames=105232682,1052323de,105232344 libcoreclr_base=104dda000
  x1/aspnet-fw-a/try1 fault=0x15e620020 rip=0x36ec058687(687) rax=0x15e620000 rdi=0x15e620020 rbx=0x110 rdx=0x15e620090 frames=15da4b682,15da4b3de,15da4b344 libcoreclr_base=15d5f3000
  x1/aspnet-fw-a/try2 fault=0x105430020 rip=0x1c3367687(687) rax=0x105430000 rdi=0x105430020 rbx=0x110 rdx=0x105430090 frames=10484b682,10484b3de,10484b344 libcoreclr_base=1043f3000
  x1/aspnet-fw-a/try3 fault=0x101730020 rip=0x10e257687(687) rax=0x101730000 rdi=0x101730020 rbx=0x110 rdx=0x101730090 frames=100b58682,100b583de,100b58344 libcoreclr_base=100700000

Counts and invariants over all 49 consoles (computed by script from the console text):
  count rip_low12=bf7 frames_low12=682,3de,344 : 36 consoles
  count rip_low12=f37 frames_low12=3f9,f52,e16 : 6 consoles
  count rip_low12=687 frames_low12=682,3de,344 : 7 consoles
  fault address low 16 bits all 0x0020: True  rax==fault-0x20 all: True  rdi==fault all: True  rbx==0x110: Counter({'0x110': 49})  rdx==rax+0x90: True
  consoles 49 min fault 0x101040020 max fault 0x15e620020

Reading of the table:
- Always error code 6 (write, page not present, user), code 1 (SEGV_MAPERR) in "signal 11 received by tid 2, errno 0, code 1". SEGV_MAPERR is what nanos sends when no vmap covers the address (src/unix/unix.c lines 318-342: vmap_from_vaddr fails, deliver_fault_signal(SIGSEGV, t, vaddr, SEGV_MAPERR) at line 337). A page that is mapped but PROT_NONE would be reported differently (the protection fault path, line 361). So at the moment of the fault nanos has no mapping at all at the address.
- The fault address is always base + 0x20 where base is 64 KB aligned, between 0x101040020 and 0x15e620020 (right above 4 GB, where nanos places mmap, PROCESS_VIRTUAL_HEAP_START 0x100000000 in src/unix/unix_internal.h line 69).
- rax = rcx = r14 = r15 = base, rdi = base + 0x20, rbx = 0x110 and rdx = base + 0x90 in all 49 consoles.
- tid 2 is the main thread: the repro program prints pid=2 on nanos (run 46243729602, line "R start pid=2"), and the first process of nanos has tid = pid = 2. So the fault is not in a second thread; I had assumed so from the number, and that is wrong.
- rip is a random high address (ASLR of the C library) whose low 12 bits are the same in 36 consoles (0xbf7), in 7 (0x687, another C library build, rows fw-a and the aspnetapp row) and in 6 (0xf37, btcpay). The frames are in libcoreclr, a few MB above the fault address (the first-fit placement of the libraries).

A.2 What code writes there (the 36 consoles with rip 0xbf7 and frames 682/3de/344; the 7 with rip 0x687 have the same frames and another C library build, the 6 btcpay consoles have another libcoreclr; those were not disassembled, only the register values are the same; read from the libraries of the image, run 46244648366; image mcr.microsoft.com/dotnet/aspnet:11.0@sha256:ca396ece3f2a2e62c7a03f1d7d710b8bc7e8c9dea5597d091178d9f5bfca13f0, Ubuntu 26.04, glibc)
- rip offset 0xbf7 in libc.so.6 at 0x197bf7 is "vmovdqa %ymm1,(%rdi)", the forward loop of the AVX memmove/memcpy for a size above 128 bytes. Just before it: "mov %rdi,%rcx; or $0x1f,%rdi; ... inc %rdi" (the destination is rounded up to the next 32 bytes, so rdi = base + 0x20 for a destination base, and rcx and rax keep the destination), "lea -0x80(%rcx,%rdx,1),%rdx" (rdx = destination + length - 0x80, so rdx = base + 0x90 means length 0x110), and the head of the destination (base .. base+0x1f) is stored after the loop. So this is the first store of memcpy(base, source, 0x110): all registers of the table fit (rbx = 0x110 is the length kept by the caller).
- The three first frames (low 12 bits 682, 3de, 344, distances 0x2a4 and 0x9a) match exactly one chain in libcoreclr.so: return addresses 0x458682, 0x4583de, 0x458344 (script scripts/repro/clr-libs.py, mode chain). The caller of the copying function is at 0x458682 (the call just before it goes to 0x375710).
- The function at libcoreclr 0x375710 does, in this order (from the disassembly, stripped binary, names are not known): get a singleton (call 0x158340), call 0x249ee0 with the size at 0x510130 (a reserve; the result is stored in the global at 0x50fa10), call 0x15b610 with that pointer, the same size and flag 1 (a commit; its return value is not used), then call 0x17b780(singleton, pointer, 0x110, 0) which returns the destination, then call memcpy(destination, 0x451c30, 0x110) (the table at 0x451c30..0x451d40 of the library: the difference is 0x110). That memcpy is the faulting instruction.
- 0x15b610 with W^X off (the aspnet-hn rows set DOTNET_EnableWriteXorExecute=0, see package.manifest of hr/art/top30-aspnet-hn-a; for the other rows not checked; the flag at 0x50d798 is not 1) goes to the PAL commit (0x2037d0 -> 0x4778f0); with the flag 1 it calls mprotect(ptr, size, 3 + 2*exec) and returns 0 when mprotect returns -1, the pointer otherwise.
- What 0x249ee0 and 0x17b780 do inside was not read to the end (long functions, stripped). That the base is 64 KB aligned matches the allocation granularity of the CLR allocators; which allocator it is (the executable memory allocator of the PAL, a loader heap) was not determined.
So the CLR writes the first 0x110 bytes of a table into a block that it believes it has reserved and committed, and nanos has no mapping there. The commit result is ignored by this caller, so a failed commit would not stop it; but a failed commit of a reserved range leaves a PROT_NONE mapping (SEGV_ACCERR), not a missing one. A missing vmap means the reservation itself is not (or no longer) in the process map: it was never created at that address, or it was removed (munmap, MAP_FIXED, or a mapping that nanos placed elsewhere than the CLR thinks).

A.3 What nanos does (master 88bc9c3, src/unix/mmap.c unless said)
- mmap, line 1266. MAP_NORESERVE, MAP_LOCKED, MAP_STACK and others are accepted and ignored (comment line 1297). A hint (no MAP_FIXED, address not 0): the hint is used if the range does not intersect any vmap, otherwise the call goes on as if there were no hint (lines 1331-1336, message "hint ... collides, reverting to allocation" only through thread_log). The hint is not checked against USER_LIMIT or mmap_min_addr (only the MAP_FIXED branch calls validate_mmap_range). No address is picked below 0x100000000 for a normal request (PROCESS_VIRTUAL_MMAP_RANGE, unix_internal.h line 72); with MAP_32BIT the range is 2 GB to 4 GB. Address choice: process_get_virt_range_locked (line 705), first gap that fits, randomized inside it when ASLR is on (vmap_select_addr, line 678).
- MAP_FIXED: the old vmaps in the range are removed (process_remove_range_locked, line 1427) and the new vmap is inserted, merged with equal neighbours (allocate_vmap_locked, line 583; vmap_compare_attributes, line 535).
- mprotect, line 1091 and vmap_update_protections_locked line 1058: ENOMEM if the range has any gap (rangemap_range_find_gaps) and then nothing is changed, so a range that spans two mappings with a hole in between is refused entirely (Linux changes the part before the hole and then returns ENOMEM; measured, see below); EACCES if the new protection is not in allowed_flags of the vmap (anon_perms; only with the manifest key exec_protection, unix.c line 795, is exec plus write refused, not the default). The vmaps are split and merged (vmap_update_flags_intersection, line 996), then update_map_flags changes the page table entries.
- munmap, line 1453: removes the vmaps of the range and unmaps the pages (no check that something was mapped). madvise, line 1474: only MADV_DONTNEED (unmaps the pages of the range, the vmaps stay), MADV_HUGEPAGE and MADV_NOHUGEPAGE act; every other advice (MADV_FREE, MADV_DONTDUMP, MADV_DODUMP) returns 0 (line 1489); ENOMEM if the range has a gap.
- Demand paging: anonymous pages are mapped on the first touch (demand_anonymous_page line 226, new_zeroed_pages line 164); with VMAP_FLAG_THP (set for every anonymous mmap, line 1345) the fault maps the largest aligned power-of-two window (up to mmap_info.thp_max_size = pageheap_max_pagesize(), line 1625, or 4 KB with the manifest key transparent_hugepage "never", line 1619) that lies inside the vmap and is not mapped yet. The fault runs under the vmap lock (unix.c lines 320-375). Out of memory in the fault gives an error status, not a missing vmap.
- There is no limit on the number of mappings and no overcommit check in this file: a PROT_NONE reservation of 256 GB succeeds (measured, below). I found no code path in these files that returns ENOMEM for the .NET 9 case "Out Of Memory (0x8007000E)" other than the cases above; the cause of that message was not measured.
- memfd_create is not implemented (ENOSYS, measured). The CLR uses it for the W^X double mapping (default on in .NET 7 and later); the rows turn it off with DOTNET_EnableWriteXorExecute=0. A row with W^X on was not run here.

A.4 The repro (scripts/repro/clr-mmap.c, text in the repository; build gcc -O1 -static -pthread; run on the runner and on nanos with "ops run", smp 1 and smp 2)
Tests and what was measured, nanos and Linux gave the same result unless a difference is named:
- T1: reserve 8, 64 and 256 GB PROT_NONE with MAP_NORESERVE, commit 4 MB pieces by mprotect at five offsets (start, 1 MB, 100 MB, middle, end), write at base+0x20 and every page, read back: 0 faults, a write into the part still PROT_NONE gives si_code 2 (ACCERR) as on Linux. (46243729602, lines "R T1-...").
- T2: MAP_FIXED PROT_NONE over the middle of a committed range, then mprotect back to RW, and MAP_FIXED RW over a PROT_NONE part: all as Linux, the recommitted page reads 0.
- T3: madvise DONTNEED, FREE (returns 0 and does nothing in nanos; the data is not checked), DONTNEED plus mprotect NONE, recommit: as Linux. madvise over the end of the mapping gives ENOMEM on both.
- T4: 200 times "reserve size+64 KB, trim to a 64 KB aligned block by munmap of head and tail, mprotect RW, write at +0x20": 0 faults.
- T5: 4 threads commit and decommit interleaved 64 KB chunks of one reservation (3000 rounds each; decommit by MAP_FIXED PROT_NONE or by DONTNEED plus mprotect NONE): 0 faults, smp 1 and 2.
- T6: 4 threads, 1500 rounds each of reserve, trim, commit, write, check that no other thread changed the bytes (overlap check), munmap: 0 faults, 0 overlaps.
- T7: memfd_create fails with ENOSYS on nanos; works on Linux (two mappings of different protection then work).
- T8: a free hint is honoured (0x2a0000000 returned); MAP_FIXED_NOREPLACE over a mapping gives EEXIST; mprotect over a range with a hole returns ENOMEM on both, but after it the part before the hole is still PROT_NONE in nanos (write gives si_code 2) while on Linux it was changed (write succeeds). This is the one memory difference found. Whether the CLR depends on it was not shown.
- T9 (run 46244178384): a 32 MB committed range, 4 KB, 2 MB and 1 GB aligned, a 64 KB hole made five ways (MAP_FIXED NONE, DONTNEED plus NONE, mprotect NONE only, munmap plus MAP_FIXED RW, DONTNEED only), the neighbour pages checked: no page lost, in default mode and with transparent_hugepage never (the nanos3 run of that job). One line of the output ("Linux: 16") is a mistake of the test text (the byte read is at +0x20, not at the start of the page); nanos and Linux print the same value there.
- T10: three threads first-touch the same fresh 2 MB range at the same time, 300 rounds, with a fourth thread that splits and merges other mappings: 0 faults.
- T11 (run 46244934660): commit with read+write+exec by mprotect (4 KB, 64 KB, 1 MB), then memcpy of 0x110 bytes to the start, through a function pointer so that the C library routine is used; and a 1 GB reservation at a hint, 64 chunks of 64 KB committed RWX and written with memcpy: 0 faults, mprotect(RX) also returns 0. In the smp 2 run the 1 GB hint 0x280000000 was not honoured (the call returned 0x11c80d000), in the smp 1 run it was.
Total: no signal 11, no wrong answer, in all of these on nanos with accel=kvm. The signal 11 of the rows was NOT reproduced by this program.

A.5 Hypotheses
Excluded by the runs (for the call patterns above, on this kernel and this runner; not excluded for other patterns):
- A partial mprotect of a PROT_NONE reservation (no fault in T1, T5, T6).
- MAP_FIXED over part of a reservation, decommit and recommit (T2, T9).
- madvise DONTNEED and FREE then rewrite (T3).
- The 64 KB over-allocate and trim alignment trick (T4, T6).
- A race of several threads on neighbouring chunks, or on the same fresh pages (T5, T6, T10), also with a splitting thread.
- A hole made inside a range that the fault handler maps with a huge window (T9, with and without transparent_hugepage never).
- Reservations of 8, 64 and 256 GB and a commit far from the start (T1).
- Commit with exec and write (RWX) and copying 0x110 bytes with the C library memcpy (T11).
- A second thread as the cause: the fault is in the main thread (pid 2).
- The accelerator as the reason the repro stays quiet: the repro ran with accel=kvm like the rows; a run without kvm was not made, so nothing is claimed about it.
Not excluded and not tested:
- The hint path used by the CLR to reserve its allocator memory near libcoreclr (the CLR code that does it was not read; the lib was not run). The repro does one reserve with a hint, and in one of the two runs the hint was not honoured, so the behaviour on collision is where the CLR and nanos can disagree; the code of the CLR that follows a result different from the hint was not read.
- Ordering inside the init of the CLR: the commit result is ignored by the caller (0x375710), but a failed commit does not give MAPERR.
- A vmap that disappears because of a call of the CLR that the repro does not do (mremap, munmap of a range larger than intended, a MAP_FIXED over the reservation by another component, for example the loader of a library placing a segment over it).
- The role of ASLR: the rows fail about 2 of 3 starts and the addresses change per try; a layout-dependent collision would fit, but no layout was compared between a good and a bad start.
- The .NET 9 "Out Of Memory (0x8007000E)" on CoreLib: may be the same family (a reservation that does not end up where the CLR expects); no evidence for or against.
- W^X enabled (memfd_create ENOSYS) was not run.

A.6 What to do next (not done, no CI attempts left in this task)
1. Run one aspnet row with the strace klib and the syscall trace of mmap, mprotect, munmap, madvise (the ops flags --trace / --syscall-summary add the klib strace, per ops cmd/flags_run_local_instance.go lines 82-83; the earlier rows with debugsyscalls "t" printed nothing because the klib was not loaded). The log then shows what the CLR asked for the block at base and what nanos answered, for a failing start. This is the measurement that settles A.
2. Disassemble 0x249ee0, 0x17b780 and the PAL reserve and commit (0x2037d0 -> 0x4778f0) to name the allocator.
3. Compare the layout (addresses of the mmap results) of a start that works and a start that fails.

A.7 Text that could be posted upstream (not posted)
Title: .NET 11 (ASP.NET) stops with signal 11 at the first memcpy into a freshly reserved block; abseil prints "pthread_getschedparam failed: 1"
Body, part 1: sched_getparam, sched_getscheduler (and sched_setparam, sched_rr_get_interval, getpriority) are not implemented and return ENOSYS. glibc pthread_getschedparam then returns 1, which abseil (mutex.cc:956) prints as "RAW: pthread_getschedparam failed: 1". With a trivial static program: raw sched_getparam(0) = -1 errno 38, pthread_getschedparam(pthread_self()) = 1 on the main thread; on Linux both are 0. sched_get_priority_min/max and sched_setscheduler are registered as no-ops (src/unix/syscall.c 2455-2457); the others could return 0 with SCHED_OTHER and priority 0.
Body, part 2: dotnet/aspnet:11.0 (digest sha256:ca396ece3f2a2e62c7a03f1d7d710b8bc7e8c9dea5597d091178d9f5bfca13f0, DOTNET_EnableWriteXorExecute=0) started on nanos with kvm stops in about 2 of 3 starts with "signal 11 ... code 1 ... lastvector 0xe, error code 6, fault address base+0x20" (base 64 KB aligned, between 0x101000000 and 0x15e000000). The faulting instruction is the first store of a 0x110 byte memcpy (glibc AVX loop, rdi = base+0x20, rdx = base+0x90) in libcoreclr+0x375710, into a block that the runtime has just reserved and committed. SEGV_MAPERR means nanos had no vmap there. A C program with the same mmap, mprotect (also RWX), MAP_FIXED, madvise and memcpy patterns, single and multi threaded, does not fail on the same kernel. One difference found: mprotect over a range with a hole returns ENOMEM without changing the part before the hole (Linux changes it). Question: has anyone seen a reservation made with a hint near the library end disappear, or does the strace trace of mmap, mprotect and munmap of a failing start show something? I can attach the console logs and the repro (scripts/repro/clr-mmap.c).
