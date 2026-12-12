// ADR-140: the core's Windows job-tree routine and its callers, whose order and fallbacks are platform-neutral Go tests driven
// by fakes (core/hooks/wintree_test.go), so they run on every platform; the kernel32 half runs only on Windows.
import test from 'node:test'
import { goTests, noGo as skip } from './helpers/go-tests.mjs'

test('the job-tree routine takes every branch it claims', { skip }, () => {
  goTests(['TestWinTreeAdoptResumesWhateverTheJob', 'TestWinTreeAdoptKillsWhatItCannotResume', 'TestWinTreeEndPrefersTheJob',
    'TestWinTreeEndFallsBackToTaskkill', 'TestWinTreeReleaseClosesOnlyAHeldJob', 'TestWinTreeReapIsBounded'])
})

test('the shell hook hands the deadline the tree it adopted', { skip }, () => {
  goTests(['TestShellHookAdoptsWhatItStarted'])
})

test('a failed adoption and an unconfirmed cleanup write the trace rows they claim', { skip }, () => {
  goTests(['TestHookTraceRowsOnAdoptionAndCleanup'])
})

test('a run() tree is ended at the deadline and when the command returns', { skip }, () => {
  goTests(['TestWinTreeWatchEndsAtTheDeadline', 'TestWinTreeWatchEndsWhatTheCommandLeft', 'TestWinTreeWatchKillsWhatItCannotResume',
    'TestWinTreeWatchCleanupKeepsTheDeadlineFallback'])
})

test('a job with a live child is stopped even when the leader exited successfully', { skip }, () => {
  goTests(['TestWindowsFenceSettlement', 'TestRunBounded'])
})

test('a blocked check output stream cannot hold a finished Windows job lease or reuse a pass', { skip }, () => {
  goTests(['TestRunBoundedStalledOutput', 'TestCheckCLIStalledStderr', 'TestCheckCLIWaitPendingLease'])
})

test('native reruns cannot restore stale passes when observation or ledger access fails', { skip }, () => {
  goTests(['TestCheckCLIReadOnlyRerun', 'TestCheckCLIRerunWithoutObservation', 'TestCheckCLIDanglingLedger',
    'TestCheckCLILedgerReportCountsOnlyRuns', 'TestCheckCLICommitAfterOutage', 'TestFastWritePrefixNeedsWholeOrderedBytes',
    'TestCheckRowCountMatchesImporter'])
})
