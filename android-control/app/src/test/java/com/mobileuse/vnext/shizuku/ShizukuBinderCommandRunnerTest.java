package com.mobileuse.vnext.shizuku;

/**
 * Host-JVM tests of the single-lock direct shellCommand coordinator.
 */
public final class ShizukuBinderCommandRunnerTest {
    public static void main(String[] args) throws Exception {
        completesOnlyWhenEveryFactArrivedInTime();
        rejectsLateStreamCompletion();
        overflowOutranksEverything();
        mutatingCallFailureNeverFallsBack();
        readonlyFailureFallsBackOnlyWithUntouchedStreams();
        predispatchFailureFallsBackOnlyWithUntouchedStreams();
        interruptedWaitClosesAdmission();
        deadlineClosesAdmissionBeforeInvoke();
        normalizesExitCodes();
        System.out.println("ShizukuBinderCommandRunnerTest passed");
    }

    private static void completesOnlyWhenEveryFactArrivedInTime() {
        MutableClock clock = new MutableClock();
        ShizukuBinderCommandRunner runner = new ShizukuBinderCommandRunner(clock);
        check(runner.beginInvoke(1000L), "invoke admitted");
        runner.onInvokeReturned();
        runner.onResultCode(0);
        runner.onStdoutDone(false, false, false);
        runner.onStderrDone(false, false, false);
        check(runner.awaitTerminal(1000L, true) == ShizukuBinderCommandRunner.OUTCOME_COMPLETED,
                "all facts in time complete");
        check(runner.resultCode() == 0, "result code");
    }

    private static void rejectsLateStreamCompletion() {
        MutableClock clock = new MutableClock();
        ShizukuBinderCommandRunner runner = new ShizukuBinderCommandRunner(clock);
        runner.onInvokeReturned();
        runner.onResultCode(0);
        clock.set(500L);
        runner.onStdoutDone(false, false, true);
        runner.onStderrDone(false, false, true);
        check(runner.awaitTerminal(400L, false)
                        == ShizukuBinderCommandRunner.OUTCOME_TIMED_OUT,
                "a stream that finished after the deadline is a timeout");
    }

    private static void overflowOutranksEverything() {
        MutableClock clock = new MutableClock();
        ShizukuBinderCommandRunner runner = new ShizukuBinderCommandRunner(clock);
        runner.onStdoutDone(false, true, true);
        // The other stream never ends; overflow alone must be terminal.
        check(runner.awaitTerminal(10_000L, true)
                        == ShizukuBinderCommandRunner.OUTCOME_OVERFLOW,
                "one overflowing stream ends the wait");
        check(!runner.beginInvoke(10_000L), "overflow closes admission");
    }

    private static void mutatingCallFailureNeverFallsBack() {
        MutableClock clock = new MutableClock();
        ShizukuBinderCommandRunner runner = new ShizukuBinderCommandRunner(clock);
        runner.onCallFailed();
        check(runner.awaitTerminal(10_000L, true)
                        == ShizukuBinderCommandRunner.OUTCOME_CALL_FAILED,
                "a mutating call failure is terminal");
    }

    private static void readonlyFailureFallsBackOnlyWithUntouchedStreams() {
        MutableClock clock = new MutableClock();
        ShizukuBinderCommandRunner clean = new ShizukuBinderCommandRunner(clock);
        clean.onCallFailed();
        clean.onStdoutDone(false, false, false);
        clean.onStderrDone(false, false, false);
        check(clean.awaitTerminal(10_000L, false)
                        == ShizukuBinderCommandRunner.OUTCOME_READONLY_FALLBACK,
                "read-only failure with empty streams falls back");

        ShizukuBinderCommandRunner attempted = new ShizukuBinderCommandRunner(clock);
        attempted.onCallFailed();
        attempted.onStdoutDone(false, false, true);
        attempted.onStderrDone(false, false, false);
        check(attempted.awaitTerminal(10_000L, false)
                        == ShizukuBinderCommandRunner.OUTCOME_CALL_FAILED,
                "any write attempt forbids the fallback");

        ShizukuBinderCommandRunner failedStream = new ShizukuBinderCommandRunner(clock);
        failedStream.onCallFailed();
        failedStream.onStdoutDone(true, false, false);
        failedStream.onStderrDone(false, false, false);
        check(failedStream.awaitTerminal(10_000L, false)
                        == ShizukuBinderCommandRunner.OUTCOME_CALL_FAILED,
                "a failed drain forbids the fallback");
    }

    private static void predispatchFailureFallsBackOnlyWithUntouchedStreams() {
        MutableClock clock = new MutableClock();
        ShizukuBinderCommandRunner runner = new ShizukuBinderCommandRunner(clock);
        runner.onPreDispatchFailed();
        runner.onStdoutDone(false, false, false);
        runner.onStderrDone(false, false, false);
        check(runner.awaitTerminal(10_000L, true)
                        == ShizukuBinderCommandRunner.OUTCOME_PRE_DISPATCH_FAILED,
                "a local pre-dispatch failure falls back even for a write");

        ShizukuBinderCommandRunner attempted = new ShizukuBinderCommandRunner(clock);
        attempted.onPreDispatchFailed();
        attempted.onStdoutDone(false, false, true);
        attempted.onStderrDone(false, false, false);
        check(attempted.awaitTerminal(10_000L, true)
                        == ShizukuBinderCommandRunner.OUTCOME_CALL_FAILED,
                "a stream write before the local failure is not a clean handoff");
    }

    private static void interruptedWaitClosesAdmission() throws Exception {
        final ShizukuBinderCommandRunner runner =
                new ShizukuBinderCommandRunner(new MutableClock());
        final Thread waiter = Thread.currentThread();
        Thread interrupter = new Thread(new Runnable() {
            @Override
            public void run() {
                try {
                    Thread.sleep(30L);
                } catch (InterruptedException interrupted) {
                    Thread.currentThread().interrupt();
                    return;
                }
                waiter.interrupt();
            }
        });
        interrupter.start();
        int outcome = runner.awaitTerminal(10_000L, true);
        interrupter.join();
        check(outcome == ShizukuBinderCommandRunner.OUTCOME_INTERRUPTED, "interrupted outcome");
        check(Thread.interrupted(), "interrupt flag restored");
        check(!runner.beginInvoke(10_000L), "interrupted wait closes admission");
    }

    private static void deadlineClosesAdmissionBeforeInvoke() {
        MutableClock clock = new MutableClock();
        clock.set(200L);
        ShizukuBinderCommandRunner runner = new ShizukuBinderCommandRunner(clock);
        check(!runner.beginInvoke(100L), "expired deadline refuses invoke");
        check(!runner.beginInvoke(100L), "a refused invoke stays closed");
    }

    private static void normalizesExitCodes() {
        check(ShizukuBinderCommandRunner.normalizeShellExitCode(0) == 0, "zero exit");
        check(ShizukuBinderCommandRunner.normalizeShellExitCode(7) == 7, "low byte exit");
        check(ShizukuBinderCommandRunner.normalizeShellExitCode(256) == 1, "zero low byte");
        check(ShizukuBinderCommandRunner.normalizeShellExitCode(-1) == 255, "negative exit");
    }

    private static final class MutableClock implements ShizukuBinderCommandRunner.Clock {
        private long now;

        void set(long value) {
            now = value;
        }

        @Override
        public long elapsedMillis() {
            return now;
        }
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }
}
