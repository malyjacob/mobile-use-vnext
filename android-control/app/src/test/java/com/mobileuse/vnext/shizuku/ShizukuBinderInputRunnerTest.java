package com.mobileuse.vnext.shizuku;

/**
 * Pure JVM tests for {@link ShizukuBinderInputRunner}: the early and late
 * {@code ResultReceiver} orderings, the two-fact completion rule, the
 * pre-dispatch/call-failure split, timeout and interruption, exit-code
 * normalization, and the lost-wakeup regression.
 */
public final class ShizukuBinderInputRunnerTest {

    public static void main(String[] args) {
        normalizeExitCodes();
        resultCodeBeforeInvoke();
        invokeBeforeResultCode();
        invokeAloneDoesNotComplete();
        preDispatchFailure();
        callFailure();
        timeout();
        beginInvokeAdmission();
        lateCompletionAfterDeadline();
        completedInTimeSurvivesLateWake();
        interruption();
        lostWakeupRegression();
        System.out.println("ShizukuBinderInputRunnerTest passed");
    }

    private static void normalizeExitCodes() {
        check(ShizukuBinderInputRunner.normalizeShellExitCode(0) == 0, "0 stays 0");
        check(ShizukuBinderInputRunner.normalizeShellExitCode(1) == 1, "1 stays 1");
        check(ShizukuBinderInputRunner.normalizeShellExitCode(255) == 255, "255 stays 255");
        check(ShizukuBinderInputRunner.normalizeShellExitCode(-1) == 255, "-1 becomes 255");
        check(ShizukuBinderInputRunner.normalizeShellExitCode(256) == 1, "256 becomes 1");
        check(ShizukuBinderInputRunner.normalizeShellExitCode(-256) == 1, "-256 becomes 1");
        check(ShizukuBinderInputRunner.normalizeShellExitCode(300) == 44, "300 keeps low 8 bits");
        check(ShizukuBinderInputRunner.normalizeShellExitCode(Integer.MIN_VALUE) == 1,
                "low zero bits become 1");
    }

    private static void resultCodeBeforeInvoke() {
        ElapsedClock clock = new ElapsedClock();
        ShizukuBinderInputRunner runner = new ShizukuBinderInputRunner(clock);
        runner.onResultCode(0);
        check(runner.awaitTerminal(clock.elapsedMillis() + 20L)
                        == ShizukuBinderInputRunner.OUTCOME_TIMED_OUT,
                "a result code alone does not complete the call");
        runner.onInvokeReturned();
        check(runner.awaitTerminal(clock.elapsedMillis() + 1000L)
                        == ShizukuBinderInputRunner.OUTCOME_COMPLETED,
                "callback-first ordering completes once invoke returns");
        check(runner.resultCode() == 0, "callback-first result code");
    }

    private static void invokeBeforeResultCode() {
        final ElapsedClock clock = new ElapsedClock();
        final ShizukuBinderInputRunner runner = new ShizukuBinderInputRunner(clock);
        final long deadline = clock.elapsedMillis() + 2000L;
        final int[] outcome = new int[1];
        Thread waiter = new Thread(new Runnable() {
            @Override
            public void run() {
                outcome[0] = runner.awaitTerminal(deadline);
            }
        }, "runner-late-receipt");
        waiter.start();
        runner.onInvokeReturned();
        sleep(20L);
        runner.onResultCode(-1);
        join(waiter);
        check(outcome[0] == ShizukuBinderInputRunner.OUTCOME_COMPLETED,
                "invoke-first ordering completes when the receipt arrives");
        check(runner.resultCode() == -1, "invoke-first result code");
    }

    private static void invokeAloneDoesNotComplete() {
        ElapsedClock clock = new ElapsedClock();
        ShizukuBinderInputRunner runner = new ShizukuBinderInputRunner(clock);
        runner.onInvokeReturned();
        check(runner.awaitTerminal(clock.elapsedMillis() + 20L)
                        == ShizukuBinderInputRunner.OUTCOME_TIMED_OUT,
                "an invoke return without a receipt is not completion");
    }

    private static void preDispatchFailure() {
        ElapsedClock clock = new ElapsedClock();
        ShizukuBinderInputRunner runner = new ShizukuBinderInputRunner(clock);
        runner.onPreDispatchFailed();
        check(runner.awaitTerminal(clock.elapsedMillis() + 1000L)
                        == ShizukuBinderInputRunner.OUTCOME_PRE_DISPATCH_FAILED,
                "pre-dispatch failure is recoverable");
    }

    private static void callFailure() {
        ElapsedClock clock = new ElapsedClock();
        ShizukuBinderInputRunner runner = new ShizukuBinderInputRunner(clock);
        runner.onInvokeReturned();
        runner.onCallFailed();
        check(runner.awaitTerminal(clock.elapsedMillis() + 1000L)
                        == ShizukuBinderInputRunner.OUTCOME_CALL_FAILED,
                "a failed remote call is never a pre-dispatch failure");
    }

    private static void timeout() {
        ElapsedClock clock = new ElapsedClock();
        ShizukuBinderInputRunner runner = new ShizukuBinderInputRunner(clock);
        runner.onInvokeReturned();
        long deadline = clock.elapsedMillis() + 40L;
        check(runner.awaitTerminal(deadline)
                        == ShizukuBinderInputRunner.OUTCOME_TIMED_OUT,
                "missing receipt times out");
        check(clock.elapsedMillis() >= 30L, "timeout respected the deadline");
        runner.onResultCode(0);
        check(runner.awaitTerminal(deadline)
                        == ShizukuBinderInputRunner.OUTCOME_TIMED_OUT,
                "a receipt after the deadline cannot complete the call");
    }

    private static void beginInvokeAdmission() {
        ElapsedClock clock = new ElapsedClock();
        ShizukuBinderInputRunner runner = new ShizukuBinderInputRunner(clock);
        check(runner.beginInvoke(clock.elapsedMillis() + 1000L),
                "a worker before the deadline may invoke");

        ElapsedClock expiredClock = new ElapsedClock();
        ShizukuBinderInputRunner expired = new ShizukuBinderInputRunner(expiredClock);
        check(!expired.beginInvoke(expiredClock.elapsedMillis() - 1L),
                "a worker after the deadline must not invoke");
        check(expired.awaitTerminal(expiredClock.elapsedMillis())
                        == ShizukuBinderInputRunner.OUTCOME_PRE_DISPATCH_FAILED,
                "an expired start is a pre-dispatch rejection");

        ElapsedClock canceledClock = new ElapsedClock();
        ShizukuBinderInputRunner canceled = new ShizukuBinderInputRunner(canceledClock);
        check(canceled.awaitTerminal(canceledClock.elapsedMillis() + 10L)
                        == ShizukuBinderInputRunner.OUTCOME_TIMED_OUT,
                "the waiter timed out");
        check(!canceled.beginInvoke(canceledClock.elapsedMillis() + 1000L),
                "a worker must not invoke after the waiter gave up");
    }

    private static void lateCompletionAfterDeadline() {
        MutableClock clock = new MutableClock();
        ShizukuBinderInputRunner runner = new ShizukuBinderInputRunner(clock);
        runner.onInvokeReturned();
        clock.set(200L);
        runner.onResultCode(0);
        check(runner.awaitTerminal(100L) == ShizukuBinderInputRunner.OUTCOME_TIMED_OUT,
                "facts completed after the deadline are not a success");
    }

    private static void completedInTimeSurvivesLateWake() {
        MutableClock clock = new MutableClock();
        ShizukuBinderInputRunner runner = new ShizukuBinderInputRunner(clock);
        runner.onResultCode(5);
        clock.set(10L);
        runner.onInvokeReturned();
        clock.set(500L);
        check(runner.awaitTerminal(100L)
                        == ShizukuBinderInputRunner.OUTCOME_COMPLETED,
                "facts completed in time stay successful after a late wake");
        check(runner.resultCode() == 5, "in-time result code");
    }

    private static void interruption() {
        final ElapsedClock clock = new ElapsedClock();
        final ShizukuBinderInputRunner runner = new ShizukuBinderInputRunner(clock);
        final long deadline = clock.elapsedMillis() + 30000L;
        final int[] outcome = new int[1];
        Thread waiter = new Thread(new Runnable() {
            @Override
            public void run() {
                outcome[0] = runner.awaitTerminal(deadline);
            }
        }, "runner-interrupt");
        waiter.start();
        sleep(50L);
        waiter.interrupt();
        join(waiter);
        check(outcome[0] == ShizukuBinderInputRunner.OUTCOME_INTERRUPTED,
                "interruption is a distinct non-fallback outcome");
    }

    private static void lostWakeupRegression() {
        for (int i = 0; i < 300; i++) {
            ElapsedClock clock = new ElapsedClock();
            final ShizukuBinderInputRunner runner =
                    new ShizukuBinderInputRunner(clock);
            final int code = i;
            Thread callback = new Thread(new Runnable() {
                @Override
                public void run() {
                    runner.onResultCode(code);
                }
            }, "runner-callback");
            Thread invoke = new Thread(new Runnable() {
                @Override
                public void run() {
                    runner.onInvokeReturned();
                }
            }, "runner-invoke");
            callback.start();
            invoke.start();
            int outcome = runner.awaitTerminal(clock.elapsedMillis() + 2000L);
            join(callback);
            join(invoke);
            check(outcome == ShizukuBinderInputRunner.OUTCOME_COMPLETED,
                    "lost wakeup at iteration " + i);
            check(runner.resultCode() == code, "result code at iteration " + i);
        }
    }

    private static final class ElapsedClock implements ShizukuBinderInputRunner.Clock {
        private final long start = System.nanoTime();

        @Override
        public long elapsedMillis() {
            return (System.nanoTime() - start) / 1000000L;
        }
    }

    private static final class MutableClock implements ShizukuBinderInputRunner.Clock {
        private long now;

        @Override
        public long elapsedMillis() {
            return now;
        }

        void set(long value) {
            now = value;
        }
    }

    private static void sleep(long millis) {
        try {
            Thread.sleep(millis);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            throw new AssertionError("interrupted while waiting", e);
        }
    }

    private static void join(Thread thread) {
        try {
            thread.join(3000L);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            throw new AssertionError("interrupted while joining", e);
        }
        check(!thread.isAlive(), "thread did not finish");
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }
}
