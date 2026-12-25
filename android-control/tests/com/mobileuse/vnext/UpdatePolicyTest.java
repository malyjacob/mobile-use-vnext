package com.mobileuse.vnext;

public final class UpdatePolicyTest {
    public static void main(String[] args) {
        UpdatePolicy p = new UpdatePolicy();
        long now = 1000;
        check(p.auto && UpdatePolicy.due(now, 0), "enabled by default");
        p.checked = p.shown = now;
        p.shownCode = 100;
        check(!p.discover(100, now + UpdatePolicy.DAY - 1) && p.discover(100, now + UpdatePolicy.DAY),
                "per-version cooldown");
        p.completionDue = true;
        check(p.remaining(true, now) == 2000 && p.remaining(true, now + 1999) == 1, "settling");
        check(p.remaining(false, now + 1999) == -1, "busy interrupts, does not consume");
        check(p.remaining(true, now + 2000) == 2000 && p.remaining(true, now + 4000) == 0,
                "completion is independent of discovery");
        p.completionDue = false;
        check(p.remaining(true, now + 4500) == -1, "later");
        p.skipped = 100;
        check(!p.discover(100, now + UpdatePolicy.DAY) && p.discover(101, now), "skip one version");
        p.auto = false;
        check(!p.discover(101, now), "switch");
        check(p.normalizeClock(900) && !UpdatePolicy.due(900, p.checked), "clock rollback");

        check(!UpdateLease.abandonSession(false, true, 99, 100), "outstanding confirmation");
        check(!UpdateLease.abandonSession(false, true, 100, 0), "unknown target");
        check(UpdateLease.abandonSession(false, true, 100, 100), "OEM retained session after update");
        check(UpdateLease.abandonSession(false, true, 101, 100), "superseded update");
        check(UpdateLease.abandonSession(false, false, 99, 100), "orphan staging");
        check(UpdateLease.abandonSession(true, true, 99, 100), "explicit cancel");

        UpdateLease lease = new UpdateLease();
        lease.prepare("service", now);
        UpdateLease.Request first = lease.send();
        lease.receive(first, "other", "held", now, true);
        check(lease.phase() == UpdateLease.Phase.REQUESTING, "wrong instance");
        lease.receive(first, "service", "held", now + 5000, true);
        check(lease.phase() == UpdateLease.Phase.RELEASING, "expired");
        check(lease.send().seq == first.seq && "release".equals(lease.send().action), "same seq");
        lease.receive(first, "service", "held", now, true);
        check(lease.phase() == UpdateLease.Phase.RELEASING, "late held");
        lease.receive(lease.send(), "service", "released", now, true);
        lease.prepare("service", now);
        check(lease.send().seq > first.seq, "new attempt");
        lease.receive(lease.send(), "service", "refused", now, true);
        check(lease.phase() == UpdateLease.Phase.RELEASING, "no commit when refused");
        lease.processGone();
        lease.prepare("service", now);
        lease.receive(lease.send(), "service", "held", now, false);
        check(lease.phase() == UpdateLease.Phase.RELEASING, "busy recheck");
        lease.processGone();
        lease.prepare("service", now);
        lease.receive(lease.send(), "service", "held", now, true);
        lease.abort();
        check(lease.send() == null && !lease.stopped(true), "cancel during stop prevents commit");
        lease.processGone();
        lease.prepare("service", now);
        lease.receive(lease.send(), "service", "held", now, true);
        check(!lease.stopped(false) && lease.phase() == UpdateLease.Phase.RELEASING, "survivor");
        lease.processGone();
        lease.prepare("service", now);
        lease.receive(lease.send(), "service", "held", now, true);
        check(lease.stopped(true) && !lease.stopped(true), "exactly one handoff");
        System.out.println("UpdatePolicyTest PASS");
    }

    private static void check(boolean value, String message) {
        if (!value) throw new AssertionError(message);
    }
}
