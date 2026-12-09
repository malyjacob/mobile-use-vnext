package com.mobileuse.vnext;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.List;

/** Host-JVM tests of the bounded display-sync wake state machine. */
public final class DisplaySyncWakeSchedulerTest {
    public static void main(String[] args) {
        followsUpUntilTheCommandIsDelivered();
        stopsOnDeliveredOrExecutedCommand();
        stopsOnInstanceChangeOrStop();
        invalidationCancelsPendingFollowUps();
        rejectsStaleGenerationAndEpoch();
        supersedesAnUnfiredFollowUp();
        failedSyncOnlyCancelsItsOwnEpoch();
        System.out.println("DisplaySyncWakeSchedulerTest passed");
    }

    private static void followsUpUntilTheCommandIsDelivered() {
        Fixture fixture = new Fixture();
        fixture.scheduler.onPrepared("create-1", 9L);
        check(fixture.host.immediate == 1, "prepared sends the immediate sync");
        check(fixture.scheduler.hasActiveWake(), "cycle active");
        check(fixture.scheduler.generation() == 1L, "generation advanced");

        fixture.scheduler.onSyncCompleted(9L, Collections.<String>emptyList(),
                Collections.<String>emptyList(), false, false);
        check(fixture.host.delays.size() == 1 && fixture.host.delays.get(0) == 25L,
                "first follow-up is 25ms");
        check(fixture.scheduler.pendingGeneration() == 1L, "token generation");
        check(fixture.scheduler.pendingCommandEpoch() == 5L, "token control epoch");
        fixture.host.runLast();
        check(fixture.host.immediate == 2, "first follow-up wakes");

        fixture.scheduler.onSyncCompleted(9L, Collections.<String>emptyList(),
                Collections.<String>emptyList(), false, false);
        check(fixture.host.delays.size() == 2 && fixture.host.delays.get(1) == 75L,
                "second follow-up is 75ms");
        fixture.host.runLast();
        check(fixture.host.immediate == 3, "second follow-up wakes");

        fixture.scheduler.onSyncCompleted(9L, Collections.<String>emptyList(),
                Collections.<String>emptyList(), false, false);
        check(fixture.host.delays.size() == 2, "no third follow-up");
        check(!fixture.scheduler.hasActiveWake(), "cycle exhausted");
    }

    private static void stopsOnDeliveredOrExecutedCommand() {
        Fixture delivered = new Fixture();
        delivered.scheduler.onPrepared("create-2", 3L);
        delivered.scheduler.onSyncCompleted(3L, Arrays.asList("other", "create-2"),
                Collections.<String>emptyList(), false, false);
        check(delivered.host.delays.isEmpty() && !delivered.scheduler.hasActiveWake(),
                "delivered command ends the cycle");

        Fixture executed = new Fixture();
        executed.scheduler.onPrepared("create-3", 3L);
        executed.scheduler.onSyncCompleted(3L, Collections.<String>emptyList(),
                Arrays.asList("create-3"), false, false);
        check(executed.host.delays.isEmpty() && !executed.scheduler.hasActiveWake(),
                "executed command ends the cycle");
    }

    private static void stopsOnInstanceChangeOrStop() {
        Fixture changed = new Fixture();
        changed.scheduler.onPrepared("create-4", 1L);
        changed.scheduler.onSyncCompleted(1L, Collections.<String>emptyList(),
                Collections.<String>emptyList(), true, false);
        check(changed.host.delays.isEmpty() && !changed.scheduler.hasActiveWake(),
                "instance change ends the cycle");

        Fixture stopped = new Fixture();
        stopped.scheduler.onPrepared("create-5", 1L);
        stopped.scheduler.onSyncCompleted(1L, Collections.<String>emptyList(),
                Collections.<String>emptyList(), false, true);
        check(stopped.host.delays.isEmpty() && !stopped.scheduler.hasActiveWake(),
                "stop ends the cycle");
    }

    private static void invalidationCancelsPendingFollowUps() {
        Fixture fixture = new Fixture();
        fixture.scheduler.onPrepared("create-6", 1L);
        fixture.scheduler.onSyncCompleted(1L, Collections.<String>emptyList(),
                Collections.<String>emptyList(), false, false);
        Runnable pending = fixture.host.last();
        fixture.scheduler.onStopRequested();
        check(fixture.host.canceled.contains(pending), "pending callback canceled");
        check(!fixture.scheduler.hasActiveWake(), "cycle cleared on stop");
        fixture.host.run(pending);
        check(fixture.host.immediate == 1, "a canceled callback never syncs");
    }

    private static void rejectsStaleGenerationAndEpoch() {
        Fixture fixture = new Fixture();
        fixture.scheduler.onPrepared("create-7", 1L);
        fixture.scheduler.onSyncCompleted(1L, Collections.<String>emptyList(),
                Collections.<String>emptyList(), false, false);
        Runnable oldPending = fixture.host.last();
        fixture.scheduler.onPrepared("create-8", 1L);
        check(fixture.host.canceled.contains(oldPending),
                "a new preparation cancels the previous generation's callback");
        check(fixture.host.immediate == 2, "each preparation wakes immediately");
        fixture.host.run(oldPending);
        check(fixture.host.immediate == 2, "stale generation does not wake");

        fixture.scheduler.onSyncCompleted(1L, Collections.<String>emptyList(),
                Collections.<String>emptyList(), false, false);
        Runnable current = fixture.host.last();
        fixture.state.commandEpoch = 6L;
        fixture.host.run(current);
        check(fixture.host.immediate == 2, "stale control epoch does not wake");

        fixture.scheduler.onSyncCompleted(123L, Collections.<String>emptyList(),
                Collections.<String>emptyList(), false, false);
        check(fixture.host.delays.size() == 2, "an unrelated sync does not add follow-ups");
    }

    private static void supersedesAnUnfiredFollowUp() {
        Fixture fixture = new Fixture();
        fixture.scheduler.onPrepared("create-overlap", 1L);
        fixture.scheduler.onSyncCompleted(1L, Collections.<String>emptyList(),
                Collections.<String>emptyList(), false, false);
        Runnable first = fixture.host.last();
        // A second completion arrives before the first timer fired (coalesced
        // sync). The old timer must be canceled, not left alongside the new one.
        fixture.scheduler.onSyncCompleted(1L, Collections.<String>emptyList(),
                Collections.<String>emptyList(), false, false);
        check(fixture.host.canceled.contains(first), "the older follow-up is canceled");
        check(fixture.host.delays.size() == 2, "a second delay was scheduled");
        fixture.host.run(first);
        check(fixture.host.immediate == 1, "a superseded follow-up never wakes");
        fixture.host.runLast();
        check(fixture.host.immediate == 2, "the current follow-up wakes");
    }

    private static void failedSyncOnlyCancelsItsOwnEpoch() {
        Fixture stale = new Fixture();
        stale.scheduler.onPrepared("create-9", 4L);
        stale.scheduler.onSyncFailed(99L);
        check(stale.scheduler.hasActiveWake(), "stale failure keeps the cycle");

        Fixture current = new Fixture();
        current.scheduler.onPrepared("create-10", 4L);
        current.scheduler.onSyncCompleted(4L, Collections.<String>emptyList(),
                Collections.<String>emptyList(), false, false);
        Runnable pending = current.host.last();
        current.scheduler.onSyncFailed(4L);
        check(current.host.canceled.contains(pending), "current failure cancels the follow-up");
        check(!current.scheduler.hasActiveWake(), "current failure ends the cycle");
    }

    private static final class Fixture {
        final FakeHost host = new FakeHost();
        final FakeState state = new FakeState();
        final DisplaySyncWakeScheduler scheduler =
                new DisplaySyncWakeScheduler(host, state);
    }

    private static final class FakeHost implements DisplaySyncWakeScheduler.Host {
        final List<Runnable> posted = new ArrayList<Runnable>();
        final List<Long> delays = new ArrayList<Long>();
        final List<Runnable> canceled = new ArrayList<Runnable>();
        int immediate;

        @Override
        public void postDelayed(long delayMs, Runnable task) {
            delays.add(delayMs);
            posted.add(task);
        }

        @Override
        public void cancel(Runnable task) {
            canceled.add(task);
        }

        @Override
        public void requestImmediateSync() {
            immediate++;
        }

        Runnable last() {
            return posted.get(posted.size() - 1);
        }

        void runLast() {
            run(last());
        }

        void run(Runnable task) {
            task.run();
        }
    }

    private static final class FakeState implements DisplaySyncWakeScheduler.State {
        boolean active = true;
        boolean stopPending;
        boolean foreground = true;
        boolean destroyed;
        long commandEpoch = 5L;

        @Override
        public boolean active() {
            return active;
        }

        @Override
        public boolean stopPending() {
            return stopPending;
        }

        @Override
        public boolean foreground() {
            return foreground;
        }

        @Override
        public boolean destroyed() {
            return destroyed;
        }

        @Override
        public long commandEpoch() {
            return commandEpoch;
        }
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }
}
