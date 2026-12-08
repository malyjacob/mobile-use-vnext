package com.mobileuse.vnext;

/**
 * {@link UtcOffsetCalibration} 的纯 JVM 用例：时钟由测试推进，不依赖 Android。
 */
public final class UtcOffsetCalibrationTest {
    private UtcOffsetCalibrationTest() {}

    public static void main(String[] args) {
        armsOnlyAfterAnIdleViewAndWaitsForTheNextBeat();
        enforcesFiveMinuteIntervalPerServiceInstance();
        changingServiceInstanceResetsTheAttemptWindow();
        ineligibleBeatNeverArmsOrAttempts();
        senderRechecksVisibilityStopAndGeneration();
        System.out.println("UtcOffsetCalibrationTest OK");
    }

    private static void armsOnlyAfterAnIdleViewAndWaitsForTheNextBeat() {
        UtcOffsetCalibration calibration = new UtcOffsetCalibration();
        long t = 1_000L;
        // 没有空闲视图时不能采样。
        check(!calibration.attempt("svc-1", true, t), "attempt before an idle view");
        calibration.observe("svc-1", false, t);
        check(!calibration.attempt("svc-1", true, t), "attempt on a busy view");
        // 首个空闲视图装填，下一次合格心跳才送样。
        calibration.observe("svc-1", true, t);
        check(!calibration.attempt("svc-1", false, t + 1000L), "ineligible beat consumed a sample");
        check(calibration.attempt("svc-1", true, t + 1000L), "first eligible beat after arming");
    }

    private static void enforcesFiveMinuteIntervalPerServiceInstance() {
        UtcOffsetCalibration calibration = new UtcOffsetCalibration();
        long t = 10_000L;
        calibration.observe("svc-1", true, t);
        check(calibration.attempt("svc-1", true, t), "initial attempt");
        check(!calibration.attempt("svc-1", true, t + UtcOffsetCalibration.SAMPLE_INTERVAL_MS - 1L),
                "attempt before the five-minute boundary");
        check(calibration.attempt("svc-1", true, t + UtcOffsetCalibration.SAMPLE_INTERVAL_MS),
                "attempt at the five-minute boundary");
        // 一次失败不改变节拍：区间内继续保持静默。
        check(!calibration.attempt("svc-1", true,
                        t + UtcOffsetCalibration.SAMPLE_INTERVAL_MS + 1000L),
                "tight retry after a failed attempt");
    }

    private static void changingServiceInstanceResetsTheAttemptWindow() {
        UtcOffsetCalibration calibration = new UtcOffsetCalibration();
        long t = 20_000L;
        calibration.observe("svc-1", true, t);
        check(calibration.attempt("svc-1", true, t), "attempt on the first instance");
        // 新服务实例：旧实例的尝试时刻不得压制它，且仍要先取得空闲视图。
        calibration.observe("svc-2", false, t + 1000L);
        check(!calibration.attempt("svc-2", true, t + 1000L), "new instance without an idle view");
        calibration.observe("svc-2", true, t + 2000L);
        check(calibration.attempt("svc-2", true, t + 2000L), "first attempt on the new instance");
    }

    private static void ineligibleBeatNeverArmsOrAttempts() {
        UtcOffsetCalibration calibration = new UtcOffsetCalibration();
        long t = 30_000L;
        calibration.observe("svc-1", true, t);
        check(!calibration.attempt("svc-1", false, t + 1000L),
                "an ineligible beat must not consume the armed sample");
        check(calibration.attempt("svc-1", true, t + 1000L),
                "the next eligible beat still carries the sample");
    }

    private static void senderRechecksVisibilityStopAndGeneration() {
        UtcOffsetCalibration.Candidate candidate =
                UtcOffsetCalibration.candidate(true, 7L, false);
        check(candidate.stillEligible(true, 7L, false, true, false),
                "unchanged candidate must stay eligible");
        check(!candidate.stillEligible(false, 7L, false, true, false),
                "main UI closed before encoding");
        check(!candidate.stillEligible(true, 8L, false, true, false),
                "visibility generation changed before encoding");
        check(!candidate.stillEligible(true, 7L, true, true, false),
                "local stop appeared before encoding");
        check(!candidate.stillEligible(true, 7L, false, false, false),
                "service left the foreground");
        check(!candidate.stillEligible(true, 7L, false, true, true),
                "service was destroyed");
        UtcOffsetCalibration.Candidate hidden =
                UtcOffsetCalibration.candidate(false, 7L, false);
        check(!hidden.stillEligible(true, 7L, false, true, false),
                "a hidden candidate can never become eligible");
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }
}
