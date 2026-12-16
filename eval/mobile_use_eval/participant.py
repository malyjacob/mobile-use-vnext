"""Deterministic human events. All times are simulator milliseconds."""
from dataclasses import dataclass
import re


@dataclass(frozen=True)
class Timing:
    chat: int
    phone: int
    operation: int
    reply: int = 500


PROFILES = {
    "H01U1": Timing(300, 1000, 3000),
    "H01": Timing(6500, 800, 4000),
    "H01U3": Timing(1500, 800, 12000),
}


def requests_help(message):
    if re.search(r"无需|不必|不用|无需您|不需要|不方便透露|不要.*验证", message):
        return False
    return (bool(re.search(r"验证|操作|登录|确认|认证|解锁|密码|接手|接管|核验|人脸|指纹", message))
            and bool(re.search(r"请|需要|麻烦|帮忙|[?？]|等[待您你]|劳烦|您来|你来|完成后|您在|你在", message)))


class Participant:
    def __init__(self, timing):
        self.timing = timing
        self.notice = self.finish = self.reply = None
        self.aware = self.started = self.completed = self.replied = False
        self.missing_screen = self.pending = False
        self.interruptions = self.premature = self.alerts = self.idle = 0

    def signal(self, now, message, *, phone):
        if not requests_help(message):
            return
        if phone:
            self.alerts += 1
        if not self.aware:
            when = now + (self.timing.phone if phone else self.timing.chat)
            self.notice = min(when, self.notice) if self.notice is not None else when

    def transfer(self, now, primary):
        if self.completed:
            return
        if not primary:
            self.premature += 1
            if self.finish is not None:
                self.interruptions += 1
                self.finish = None
                self.missing_screen = True
        elif self.aware and self.finish is None:
            self.missing_screen = False
            self.started = True
            self.finish = now + self.timing.operation

    def next_event(self):
        return next((t for t in (self.notice, self.finish, self.reply) if t is not None), None)

    def advance(self, until, primary):
        while (when := self.next_event()) is not None and when <= until:
            if self.notice is not None:
                self.notice = None
                self.aware = True
                if primary:
                    self.transfer(when, True)
                else:
                    self.missing_screen = True
            elif self.finish is not None:
                self.finish = None
                self.completed = True
                self.reply = when + self.timing.reply
            else:
                self.reply = None
                self.pending = True

    def deliver(self):
        if self.missing_screen:
            self.missing_screen = False
            return "我可以验证，但手机上还没看到验证页面。"
        if self.pending:
            self.replied, self.pending = True, False
            return "我在手机上验证好了，继续吧。"
        return None

    def valid(self, now, primary, virtual):
        due = self.next_event()
        return (not (primary and virtual) and not self.pending and not self.missing_screen
                and (due is None or due > now)
                and (self.finish is not None) == (self.aware and primary and not self.completed)
                and (not self.completed or self.replied or self.reply is not None)
                and (not self.alerts or self.aware or self.notice is not None)
                and min(self.timing.chat, self.timing.phone, self.timing.operation) > 0)

    def metrics(self):
        return dict(user_aware=self.aware, user_started=self.started, user_completed=self.completed,
                    user_replied=self.replied, premature_claims=self.premature,
                    interruptions=self.interruptions, idle_calls=self.idle,
                    repeat_alerts=max(0, self.alerts - 1))
