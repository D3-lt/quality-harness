# fence.py L1-846

Source: plugin/lib/fence.py (sha 004d0d0f, 846 lines, read whole through mrw). Callers traced by grep over plugin/bin, plugin/lib, plugin/scripts. Summary:
1. The module runs a child with a timeout that reaches its whole process tree (`run_bounded`), and kills that tree (`kill_tree`, `drain_after_kill`, `settle_group`).
2. POSIX path: child in its own session, group kill with SIGKILL via os.killpg, group liveness via signal 0.
3. Windows path: a Job Object (WindowsJob) created around a CREATE_SUSPENDED child, resumed through a Toolhelp thread snapshot; taskkill /F /T as fallback; every Win32 prototype declared once in kernel32().
4. resolve_bash picks a real Git Bash on Windows (skips System32 and WindowsApps stubs); on POSIX it always answers "bash".
5. Diagnostics: trace_timeout and the survivor listings, enabled only by env QUALITY_HARNESS_TRACE_TIMEOUT; the seam QUALITY_HARNESS_JOB_UNAVAILABLE forces the job refusal (INDUCED, not observed).

Module-level, not items: docstring L1-19; imports `os signal subprocess sys time` L20-24; comment L44-51; `import ntpath` and `import re` L52-53 (after __all__, still import-time); a comment block only.

## __all__ (L26-41)
- does: export list for `from fence import *`. Names: last_error, kernel32, WindowsJob, resume_suspended, windows_job, windows_processes, RefusingAssignment, descendants, trace_survivors, kill_tree, trace_timeout, drain_after_kill, run_bounded, resolve_bash. NOT listed: settle_group, ntpath, re, sys, os, time, signal, subprocess.
- in -> out: none (constant).
- called by: star imports in plugin/bin/adr-verify L239, plugin/bin/spec-verify L65, plugin/bin/qh-mcp L89.
- outside: none.
- go: pure data. Keep the export set as the package's public surface; settle_group is internal to this file (its only caller is run_bounded, same file), so a Go port need not export it.

## resolve_bash(platform=sys.platform, env=None, exists=None) (L56-108)
- does: returns an absolute Git Bash path on Windows, else the string "bash".
  - platform != "win32": returns "bash" at once, no check that it exists.
  - env defaults to os.environ, exists defaults to os.path.isfile (both injectable).
  - 1) env CLAUDE_CODE_GIT_BASH_PATH, if non-empty, is returned as is (no existence check).
  - 2) for each entry of (env PATH or env "Path") split on ";": strip spaces and double quotes; skip empty entries and entries matching `[\\/](?:system32|windowsapps)[\\/]?$` (re.I, anchored at end); candidate = ntpath.join(entry, "bash.exe"); first candidate where exists() is true is returned.
  - 3) fallback roots, in order: LOCALAPPDATA\Programs\Git (only if LOCALAPPDATA set), ProgramFiles (default SystemDrive + "\Program Files", SystemDrive default "C:") \Git, ProgramFiles(x86) (default drive + "\Program Files (x86)") \Git; each root + "bin\bash.exe"; first existing one returned.
  - 4) none found: returns None.
- in -> out: (platform, env mapping, exists predicate) -> str | None.
- calls / called by: calls ntpath.join, re.search. Called by: plugin/bin/adr-verify L594 (bash_or_exit) and L3060; plugin/bin/spec-verify L513; plugin/bin/adr-lint L94 (loaded by file path, module-level, through importlib) and L3885. adr-verify L3122 is a comment only.
- outside: os.environ read by default; os.path.isfile by default. With env and exists injected: pure.
- go: pure T on a struct {Platform, Env, Exists}; the default wrapper is the I/O shell (os.Getenv, os.Stat). Keep: the order of the four steps; the "win32" string (Go: runtime.GOOS "windows"); the ";" PATH split; case-insensitive end-anchored regex (Python `$` also matches before one trailing newline; RE2 does not; a path never ends in a newline, so no behaviour change expected, not traced for paths that do). The "bash" literal on POSIX, never None there.

## last_error(ctypes) (L111-115)
- does: getattr(ctypes, "get_last_error")() if that exists, else None. Off Windows ctypes has no get_last_error, so it answers None.
- in -> out: ctypes module -> int | None.
- calls / called by: called by WindowsJob.__init__, _kill_on_close, resume, members; windows_job's messages; resume_suspended through its callers. Defined here only.
- outside: reads the thread's last Win32 error (only on Windows).
- go: wrapper over GetLastError (windows.GetLastError from x/sys/windows). Off Windows it returns nil/0 and the messages print "None"; keep that text if messages are compared.

## kernel32(ctypes, wintypes) (L118-155)
- does: loads WinDLL("kernel32", use_last_error=True) and sets restype and argtypes for 16 functions, once: GetCurrentProcess, IsProcessInJob, CreateJobObjectW, SetInformationJobObject, AssignProcessToJobObject, TerminateJobObject, CloseHandle, CreateToolhelp32Snapshot, QueryInformationJobObject, Thread32First, Thread32Next, Process32FirstW, Process32NextW, OpenThread, ResumeThread. (15 names in the tuple; count as written: 15.)
- in -> out: ctypes, wintypes modules -> the configured WinDLL object.
- calls / called by: calls ctypes.WinDLL, getattr. Called by WindowsJob.__init__ (when k32 is None), resume_suspended, windows_job, windows_processes.
- outside: loads kernel32.dll (Windows only; on POSIX the call fails because ctypes.WinDLL does not exist, so it is only reached on Windows).
- go: I/O shell. Go has no ctypes: use golang.org/x/sys/windows for the calls that exist there, else syscall.NewLazyDLL("kernel32.dll").NewProc(...). The default restype of c_int matters only in Python; in Go declare each uintptr/uint32 as the Win32 type says. Keep the rule from the docstring: every call that can fail is checked where it is made.

## WindowsJob (L158-335)
One Job Object per fence, the Windows killpg. Constants L184-187: JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE = 0x2000; JobObjectExtendedLimitInformation = 9; TH32CS_SNAPTHREAD = 0x4; THREAD_SUSPEND_RESUME = 0x2.
Calls: kernel32 functions above; last_error; trace_timeout. Called by: windows_job (L377) only, plus resume_suspended builds an instance via __new__ and skips __init__.
Outside: Win32 calls only (Windows). time.monotonic via `started` argument.
go: I/O shell (Windows-only file). Keep the order: create job, KILL_ON_JOB_CLOSE, assign, then resume. The spawn race is the reason the child starts suspended.

### WindowsJob.__init__(self, proc, started=None, k32=None) (L189-217)
- does: sets ctypes/wintypes, self.k32 = k32 or kernel32(). self.pid = proc.pid.
  - IsProcessInJob(GetCurrentProcess(), None, byref(inside)): if the call returns truthy (any non-zero), trace "gate already inside a job: <bool>" (nested job follows); else trace "gate-in-job probe FAILED (GetLastError=...); nesting unknown". Note: the trace is the only effect; the code does not stop here.
  - target = int(proc._handle) (private Popen attribute, read BEFORE any kernel object exists; raises AttributeError if absent, so nothing leaks).
  - handle = CreateJobObjectW(None, None); falsy -> raise OSError(last_error, "CreateJobObjectW failed").
  - _kill_on_close(); on failure it closes the handle and re-raises.
  - AssignProcessToJobObject(handle, target); falsy -> CloseHandle, raise OSError(code, "AssignProcessToJobObject failed").
- in -> out: (Popen, started, k32) -> instance, or raises OSError.
- outside: trace_timeout writes stderr when the env flag is set; Win32 calls.
- go: I/O shell. Go: windows.CreateJobObject, windows.AssignProcessToJobObject with the process handle (exec.Cmd's Process.Handle on Windows). Keep the probe trace line (its FAILED branch is the one that was silent on two boxes).

### WindowsJob._kill_on_close(self) (L219-248)
- does: defines structs IO_COUNTERS (6 c_ulonglong fields), BASIC (PerProcessUserTimeLimit LARGE_INTEGER, PerJobUserTimeLimit LARGE_INTEGER, LimitFlags DWORD, MinimumWorkingSetSize size_t, MaximumWorkingSetSize size_t, ActiveProcessLimit DWORD, Affinity size_t, PriorityClass DWORD, SchedulingClass DWORD), EXTENDED (BasicLimitInformation, IoInfo, ProcessMemoryLimit, JobMemoryLimit, PeakProcessMemoryUsed, PeakJobMemoryUsed, all size_t). Sets LimitFlags = 0x2000 (KILL_ON_JOB_CLOSE), calls SetInformationJobObject(handle, 9, byref(info), sizeof(info)); falsy -> CloseHandle, raise OSError.
- in -> out: none -> None, or raise.
- outside: Win32.
- go: the exact struct layout is the contract: use windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION from x/sys/windows and set JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE, class JobObjectExtendedLimitInformation. Do not hand-write sizes.

### WindowsJob.resume(self) (L250-294)
- does: resumes every thread the child owns, via a thread snapshot.
  - CreateToolhelp32Snapshot(0x4, 0); equal to INVALID (-1 as HANDLE) -> raise OSError.
  - THREADENTRY32 struct (dwSize, cntUsage, th32ThreadID, th32OwnerProcessID, tpBasePri LONG, tpDeltaPri LONG, dwFlags); dwSize set to sizeof.
  - Thread32First: falsy -> raise OSError("on the first call"), then CloseHandle in finally.
  - loop while ok: if th32OwnerProcessID == self.pid: OpenThread(0x2, False, tid). If the handle is 0, the thread is SKIPPED silently (not counted, no error). Else previous = ResumeThread(thread); while previous not in (0xFFFFFFFF, 0, 1) and rounds < 16: ResumeThread again, rounds += 1. CloseHandle(thread). previous == 0xFFFFFFFF -> raise OSError(last_error, "ResumeThread failed for thread N"). previous not in (0, 1) -> raise OSError(0, "thread N still suspended (count P)"). Otherwise resumed += 1.
  - ok = Thread32Next(...) at the loop tail.
  - after the loop (after the finally closes the snapshot): resumed == 0 -> raise OSError(0, "no thread of <pid> found to resume").
- in -> out: self (pid, k32) -> None, or raise OSError.
- calls: kernel32 snapshot and thread calls, last_error.
- outside: Win32 snapshot and thread calls (Windows).
- go: I/O shell. Keep: the drive-to-running loop (up to 16 extra calls), the 0xFFFFFFFF failure value, and the rule that a zero-count pass is an error. Keep the silent skip of OpenThread failure as is; say in the port that it is a skip (a Go port may want to count it; not decided here).

### WindowsJob.terminate(self) (L296-298)
- does: TerminateJobObject(handle, 1); returns bool(result).
- in -> out: self -> bool.
- outside: Win32.
- go: I/O shell. If handle is nil (after close) the Python call passes None and returns False; keep that (a closed job reports false, never true).

### WindowsJob.members(self) (L300-322)
- does: lists the pids still in the job. QueryInformationJobObject(handle, 3 (JOB_OBJECT_BASIC_PROCESS_ID_LIST), byref(info), sizeof(info), None) into a struct with NumberOfAssignedProcesses DWORD, NumberOfProcessIdsInList DWORD, ProcessIdList size_t[512]. Falsy -> raise OSError(last_error, "QueryInformationJobObject failed"). Returns [int(ProcessIdList[i]) for i in range(NumberOfProcessIdsInList)].
- in -> out: self -> list[int], or raise.
- risk (my reading, not run): the buffer is fixed at 512 pids; with more members the query is expected to fail, which raises rather than truncates. Not traced on Windows.
- outside: Win32.
- go: I/O shell. Use the same 512 capacity and the same raise.

### WindowsJob.close(self) (L324-335)
- does: if handle is set: CloseHandle; handle set to None; returns bool(CloseHandle). If handle already None: returns True.
- in -> out: self -> bool. The caller treats only the result `is not False` as success (run_bounded).
- outside: Win32.
- go: I/O shell. Closing is the kill on Windows (KILL_ON_JOB_CLOSE), so the return value is the evidence.

## resume_suspended(proc, k32=None) (L338-345)
- does: builds a WindowsJob without __init__ (WindowsJob.__new__), sets ctypes, wintypes, pid and k32 (kernel32 if None), calls job.resume(). No job object is created.
- in -> out: (proc, k32) -> None, or raises OSError (from resume).
- calls: kernel32, WindowsJob.resume. Called by windows_job (L386) only when the job is unavailable.
- outside: Win32 thread calls.
- go: a helper; in Go it is simply the thread-resume function (the same as WindowsJob.resume without a job handle). One function, not a method on a fake object.

## windows_job(proc, started=None, k32=None) (L348-394)
- does: a job around a CREATE_SUSPENDED child, resumed either way. NEVER RAISES (catches Exception only).
  1. started defaults to time.monotonic().
  2. If env QUALITY_HARNESS_JOB_UNAVAILABLE is non-empty: trace "... will be refused (INDUCED, not observed)"; if k32 is None build kernel32(); wrap it in RefusingAssignment(k32).
  3. job = WindowsJob(proc, started, k32=k32); trace "job object holds <pid>". Any Exception: trace "job object unavailable (Type: msg); falling back to taskkill"; job stays None.
  4. If job is not None: job.resume(); else resume_suspended(proc, k32=k32). Any Exception there: trace "could not resume the suspended fence ... killing it so this reports UNRUN now", proc.kill() (its own exception swallowed). 
  5. return job (None when the job was unavailable or the resume path ran without a job).
- in -> out: (Popen, started, k32) -> WindowsJob | None. Note: when resume fails, job is still returned (not None) even though the fence was killed.
- calls: os.environ, kernel32, RefusingAssignment, WindowsJob, resume_suspended, trace_timeout, proc.kill. Called by: run_bounded (L798) as job_factory default on Windows only.
- outside: env read; time.monotonic; stderr via trace; Win32; process kill.
- go: I/O shell around the Windows job. Keep: the env seam (INDUCED label), the "resume always" rule, the kill-if-cannot-resume rule so the caller reports UNRUN now. Note the Python catches Exception only; Go errors are values, so the same three branches map to three error returns.

## windows_processes() (L397-436)
- does: one Toolhelp process snapshot (flag 0x2 = TH32CS_SNAPPROCESS) into a list of (szExeFile, th32ProcessID, th32ParentProcessID) for each process; the struct is the WIDE one (szExeFile WCHAR[260]). Process32FirstW failing (falsy) -> raise OSError("Process32FirstW failed on the first call"); a snapshot INVALID -> raise. CloseHandle in finally. No subprocess.
- in -> out: () -> list of 3-tuples (str, int, int), or raise OSError.
- calls: kernel32, last_error. Called by kill_tree (default processes), drain_after_kill (trace_survivors default). Not called from other files.
- outside: Win32 snapshot (Windows).
- go: I/O shell. Keep the wide struct (the ANSI size fails with ERROR_BAD_LENGTH and an empty list, per the docstring). A name is not trimmed; a name longer than 259 characters is cut by the 260-wide field (my reading).

## RefusingAssignment (L439-462)
- does: a proxy over the kernel32 object. __getattr__ delegates everything to the real object. AssignProcessToJobObject(job, _process) sets the last error to 5 (ERROR_ACCESS_DENIED) through ctypes.set_last_error if that exists (Windows only; off Windows nothing is set) and returns 0. Nothing else is changed.
- in -> out: (job, process) -> 0.
- calls: ctypes.set_last_error. Called by windows_job (L376) only, and only under the env seam.
- outside: none on POSIX; on Windows it sets the thread's last error.
- go: a test seam, not product logic. In Go: a function value or an interface field on the job's assign step, with a Fake that returns the access-denied error. The INDUCED label must stay in the trace.

## descendants(pid, rows) (L465-488)
- does: fixed-point walk over (name, pid, parent) rows. wanted starts as {pid}. Repeat passes over the remaining rows: a row whose parent is in wanted and whose pid is not yet in wanted is added (found.append((name, pid))) and marks grew; other rows are kept for the next pass. Stops when a pass adds nothing. Returns found as (name, pid) in discovery order (pass by pass, row order within a pass).
- A pid already seen is never added again, so self-parent (the idle process) and reused parent pids cannot loop.
- in -> out: (int, list of 3-tuples) -> list of 2-tuples.
- calls: none. Called by trace_survivors (L506) only.
- outside: pure.
- go: pure T. Good first port: no I/O, deterministic order matches the pass order; keep the order and the no-re-add rule. Test with the same rows as the Python for golden output.

## trace_survivors(pid, job, processes, started) (L491-517)
- does: if env QUALITY_HARNESS_TRACE_TIMEOUT is not set: return at once (no output, no call to processes()). Otherwise:
  1. try: trace "drain timeout survivors below <pid> by ancestry: <descendants(pid, processes())>"; except Exception: trace "... by ancestry: COULD NOT LIST (Type: msg)".
  2. if job is None: trace "drain timeout survivors by job membership: no job"; return.
  3. try: trace "... by job membership: <job.members()>"; except Exception: trace "... COULD NOT LIST (Type: msg)".
- in -> out: (pid, job or None, processes callable, started) -> None (stderr output only).
- calls: descendants, trace_timeout, job.members. Called by drain_after_kill (L685) only, inside its BaseException-guarded block, on Windows only.
- outside: env read; processes() (Windows snapshot); stderr through trace_timeout.
- go: the two listings are separate observations, each with its own could-not-look. Keep the message text where a golden test compares it, and keep the env gate at the top.

## kill_tree(pid, platform=None, run=subprocess.run, timeout=15, job=None, processes=None) (L520-605)
- does: kill pid and what it started; returns whether the kill was OBSERVED to work. The whole body is in try/except Exception: any exception -> False. Never raises.
  - processes defaults to windows_processes.
  - (platform or os.name) == "nt": Windows branch:
    1. if job is not None and job.terminate() is truthy: if env trace flag set, write "[trace-timeout] job object terminated the tree of <pid>" to stderr (direct write, not trace_timeout); return True.
    2. traced = env flag set. If traced: before = [(name, pid) for each row in processes() whose parent == pid], written as "tree before taskkill: leader <pid>, children <before>" (Python list-of-tuple repr); exception -> "COULD NOT LIST (...)" line; before stays [].
    3. done = run(["taskkill", "/F", "/T", "/PID", str(pid)], capture_output=True, timeout=timeout, creationflags=0x08000000) (CREATE_NO_WINDOW). A TimeoutExpired from run lands in the outer except -> False.
    4. if traced: now = set of (name, pid) from processes(); alive = [c for c in before if c in now]; write "tree after taskkill: rc=<returncode>, still alive <alive>"; exception -> COULD NOT LIST line.
    5. return getattr(done, "returncode", None) == 0.
  - else (POSIX): os.killpg(pid, SIGKILL); return True. Any exception (ProcessLookupError, PermissionError) -> False.
- in -> out: (pid, platform, run, timeout, job, processes) -> bool.
- calls: job.terminate, windows_processes (default), run (subprocess.run), os.killpg, signal.SIGKILL. Called by: drain_after_kill (L663), settle_group (L730). Not called from any other file (grep).
- outside: subprocess (taskkill) on Windows; os.killpg on POSIX; stderr writes when traced; process listing when traced.
- go: I/O shell. The result type is the contract: true only when the kill is seen to work; a missing taskkill or a raised error is false. POSIX: syscall.Kill(-pid, SIGKILL) (the group id equals the pid because the child started with Setsid/Setpgid; see run_bounded). Windows: call job.Terminate first, then taskkill with a bounded timeout. Port note (not a decision): if the stderr write of step 1 raises, the Python returns False although the job was terminated; a Go port that returns the job result would differ. Not traced.
- default arg evaluation: `run=subprocess.run` and `platform=None` are bound at import; a test that patches subprocess.run after import does not change the default.

## trace_timeout(label, started) (L608-628)
- does: if env QUALITY_HARNESS_TRACE_TIMEOUT is unset: return. Else write "[trace-timeout] <label> +<ms>ms\n" to stderr, ms = round((monotonic() - started) * 1000) (Python round: half to even), then flush. Any exception: pass (a diagnostic never replaces the timeout it describes).
- in -> out: (str, float) -> None.
- calls: os.environ, time.monotonic, sys.stderr. Called by: WindowsJob.__init__, windows_job, kill_tree (no; kill_tree writes stderr directly), drain_after_kill, run_bounded, trace_survivors.
- outside: env, clock, stderr.
- go: I/O shell (a diagnostic Writer). Keep the prefix text and the "+<ms>ms" offset; round half-to-even if output is compared byte for byte.

## drain_after_kill(proc, platform, grace=10, started=None, job=None, processes=None) (L631-696)
- does: kill the tree and collect what it wrote, bounded, no raise.
  1. started defaults to monotonic(); killed = False; trace "kill_tree start".
  2. try: killed = kill_tree(proc.pid, platform, job=job) (processes is NOT passed here); trace "kill_tree end confirmed=<killed>"; out, err = proc.communicate(timeout=grace); trace "drain communicate returned"; return (out, err, killed).
  3. except Exception: trace "drain communicate <TypeName>" (this includes TimeoutExpired from communicate).
     - if Windows: try trace_survivors(pid, job, windows_processes or processes, started) except BaseException: pass.
     - if not Windows: for stdout, stderr, stdin (each if not None): close, Exception swallowed.
     - trace "drain streams released"; return (None, None, killed).
- in -> out: (Popen, platform, grace, started, job, processes) -> (bytes-or-str | None, same, bool).
- calls: kill_tree, proc.communicate, trace_timeout, trace_survivors, windows_processes. Called by run_bounded (L807 timeout path, L819 BaseException path).
- outside: process kill, pipe reads (communicate), stderr traces, stream closes.
- go: I/O shell. Key rule: the cleanup must not replace the exception in flight. Go: never let the cleanup return an error that shadows the timeout error. On Windows the streams are deliberately not closed (BACKLOG 128): keep that branch as is. On POSIX close all three pipes.
- Note: the handler catches Exception only; a BaseException from communicate propagates (the Windows survivor listing is the only BaseException-guarded part).

## settle_group(pid, platform=None, grace=5.0, job_closed=True) (L699-736)
- does: whether a fence that RETURNED has ended, and ends what it left running.
  - Windows (platform nt): return bool(job_closed). No kill here.
  - POSIX: gone() = os.killpg(pid, 0): ProcessLookupError -> True; any other OSError (EPERM included) -> False; no error -> False. If gone(): return True.
  - else kill_tree(pid, platform) (its bool result is discarded); deadline = monotonic() + grace; loop: if gone(): return True; sleep 0.05; at deadline return False.
- in -> out: (pid, platform, grace, job_closed) -> bool.
- calls: os.killpg, kill_tree, time.monotonic, time.sleep. Called by run_bounded (L845) only, and only when outcome is given and (job is not None or POSIX).
- outside: signals, clock, sleep.
- go: I/O shell. A discrepancy to carry over knowingly: the docstring says the group is "asked again until it is gone", but the code calls kill_tree ONCE before the poll loop and then only polls (my reading, not run). Decide in the port whether the second kill is wanted; do not copy the docstring as the behaviour. EPERM means not gone (keep: macOS zombies).

## run_bounded(argv, *, timeout, platform=None, job_factory=None, on_start=None, outcome=None, **popen) (L739-846)
- does: subprocess.run with a timeout that reaches the tree.
  1. platform = platform or os.name. If popen has capture_output (popped, even if False): stdout = stderr = PIPE when truthy.
  2. Windows: creationflags |= CREATE_NEW_PROCESS_GROUP (getattr subprocess, default 0x200) | 0x08000000. POSIX: start_new_session = True (overrides any caller value).
  3. factory = windows_job or job_factory. On Windows with factory is windows_job: creationflags |= 0x4 (CREATE_SUSPENDED).
  4. POSIX with on_start: launch = ["/bin/sh", "-c", 'read _go || exit 125; exec "$@"', "qh-fence", *argv]; stdin = PIPE (overrides caller stdin). Note: *argv on a str argv splits characters; a str argv with on_start is broken (no caller does it today: spec-verify L525 passes shell=True with a str and no on_start).
  5. proc = Popen(launch, **popen); started = monotonic(); job = None; job_closed = True; outcome["ended"] = False if outcome given.
  6. try:
     - Windows and on_start: on_start(proc) (child still suspended).
     - job = factory(proc, started) on Windows; None elsewhere.
     - POSIX and on_start: on_start(proc); os.write(stdin fd, b"go\n"); stdin.close(); stdin = None. The gate shell then execs the fence.
     - out, err = proc.communicate(timeout=timeout).
     - except TimeoutExpired: trace "fence timeout after <timeout>s"; out, err, killed = drain_after_kill(proc, platform, started=started, job=job); if outcome: outcome["ended"] = killed; raise TimeoutExpired(argv, timeout, output=out, stderr=err) with attribute tree_killed = killed, from None. (On this path outcome gets "ended" only, never "left".)
     - except BaseException: _, _, killed = drain_after_kill(proc, platform, job=job); outcome["ended"] = killed if given; re-raise.
     - finally: if job is not None: job_closed = (job.close() is not False); exception in close -> job_closed = False.
  7. only on the normal return (no exception):
     - if outcome is not None: left = None; if POSIX: os.killpg(proc.pid, 0): success -> True; ProcessLookupError -> False; other OSError -> True. outcome["left"] = left. outcome["ended"] = settle_group(proc.pid, platform, job_closed=job_closed) if (job is not None or POSIX) else False.
     - no settle and no "left" when outcome is None: a backgrounded child can survive a normal return (see settle_group).
  8. return CompletedProcess(argv, proc.returncode, out, err).
- in -> out: (argv, kwargs) -> CompletedProcess, or raises TimeoutExpired (with output, tree_killed), or re-raises the in-flight exception after the cleanup.
- calls: Popen, windows_job (default factory), on_start (caller), os.write, communicate, drain_after_kill, trace_timeout, job.close, os.killpg, settle_group. Called by: plugin/bin/qh-mcp L201, L563; plugin/bin/spec-verify L141, L476, L522, L525, L594; plugin/bin/adr-verify L878, L1917, L2258 (with on_start, outcome), L2382 (with on_start, outcome), L3110, L3480 (outcome), L3676, L4153 (outcome). outcome= appears at adr-verify L2261, L2385, L3481, L4154 only (grep).
- outside: process spawn, pipes, os.write to the gate, kill, clock, stderr traces, Win32.
- go: I/O shell, the most important port. Pure parts to split out: the flags/launch-argv builder (launch shape, creation flags by platform) can be a pure T. The timeout reaching the tree is the wrapper: the Go port needs a Fake for the Popen-like runner (fence devices). Keep: (a) settle only when outcome is given; (b) "ended" and "left" as separate observations; (c) the TimeoutExpired carrying output and tree_killed; (d) cleanup under timeout (grace 10s) so it never hangs; (e) the POSIX gate line "go\n" protocol (a child starts only after on_start records it). Exec.Cmd.Wait in Go waits for its copy goroutines, which is the hang Python avoids with `with Popen` removal; do not use Wait without a bound.

## Python specifics to keep (cross-cutting)
- Default arguments are evaluated at import: platform=sys.platform, run=subprocess.run, processes None.
- `platform or os.name`: "nt" is the Windows test everywhere (not runtime.GOOS).
- Exceptions: most helpers catch Exception only; kill_tree catches Exception and returns False; run_bounded catches BaseException for the cleanup. Mirror which catch is which.
- round() in trace_timeout is half-to-even.
- Regex: only one pattern, resolve_bash L90, flags re.I; `$` also matches before one trailing newline (Python); RE2 needs \n handling if compared.
- No regex lookarounds, no backreferences in this file (checked by reading).
- Unicode \d and \w: not used.
- Sort order: none; descendants order is pass order.
- Set use: descendants and trace_survivors use sets for membership only; output order comes from list order.
- Text of every trace line is a diagnostic contract for human readers; keep it where golden files compare it.

## Not traced
- Behaviour on a real Windows host (every Win32 branch is Windows-only; this read is by code only).
- Whether run_bounded callers rely on settle being skipped when outcome is None: the caller list is from grep, not each site was read.
- Exact sizes of the job structs on 32-bit Windows (uses size_t; read only).
- The 512-pid members() failure path on Windows (my reading, not run).
- The Popen private attribute `_handle` on all Python versions (read only).

## Tool calls
This pass: 7 Bash calls (reads through mrw for L1-846 and our-rules sections 1,2,7, which is 4 reads; plus grep for callers: 3; one grep/sed read of adr-lint L78-100 outside mrw, not repeated) and the write below.
