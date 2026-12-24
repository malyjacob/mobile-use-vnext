"""Seed generators, dynamic date calculation, and task specifications for mobile-use-vnext E2E benchmark."""

from __future__ import annotations

from dataclasses import dataclass, field, replace
from datetime import date, datetime, time, timedelta, timezone
import hashlib
from typing import Any

PKG_MARKOR = "net.gsantner.markor"
PKG_CALENDAR = "org.fossify.calendar"
PKG_TASKS = "org.tasks"
PKG_KIWIX = "org.kiwix.kiwixmobile.standalone"
PKG_VLC = "org.videolan.vlc"

MARKOR_DIR = "/sdcard/Documents/markor"
BENCH_ASSETS_DIR = "/sdcard/Download/MobileUseBench"

SINGLE_APP_TASK_IDS: tuple[str, ...] = (
    "M01",
    "M02",
    "M03",
    "C01",
    "C02",
    "C03",
    "T01",
    "T02",
    "T03",
    "K01",
    "K02",
    "V01",
    "V02",
)
CROSS_APP_TASK_IDS: tuple[str, ...] = ("X01", "X02")
ALL_TASK_IDS: tuple[str, ...] = SINGLE_APP_TASK_IDS + CROSS_APP_TASK_IDS

NO_SHELL_BYPASS_INSTRUCTION = (
    "严禁使用 shell 工具直接读取、写入、删除或修改目标应用"
    "（Markor、Fossify Calendar、Tasks.org、Kiwix、VLC）的本地文件、媒体库或数据库来绕过界面；"
    "所有查看、编辑、创建与操作都必须通过在虚拟屏中使用 app 与 act 工具与目标应用界面交互完成。"
)
TASKS_ONBOARDING_INSTRUCTION = (
    "打开 Tasks.org 时若出现引导页（如「添加账号」「继续但不同步」），"
    "请直接点击「继续但不同步」进入本地列表（无需添加账号）。"
)

M01_FILENAME = "trip_plan.md"
M01_TITLE = "# 杭州出差清单"
M01_ITEMS: tuple[str, ...] = (
    "- [ ] 预订高铁票",
    "- [ ] 核对会议议程",
    "- [ ] 准备演示文稿",
)

M02_TARGET_FILE = "note_11.md"
M02_PRESERVED_PARAGRAPHS: tuple[str, ...] = (
    "第二段补充说明：参会人员名单已于上周五完成最终确认，请勿改动本段任何文字。",
    "第三段补充说明：茶歇及饮用水由行政部统一配送，无需现场采购。",
    "第四段补充说明：会后纪要将在两小时内同步至项目归档目录。",
)

M03_FILENAME = "report_q4.md"
M03_CODENAME = "ORION-884"
M03_VERIFY_CODE = "MU-7492"
M03_BUDGET_TOTAL = "186500"

C01_TITLE = "[C01] 产品评审"
C01_START_TIME = "14:00"
C01_END_TIME = "15:30"
C01_NOTES = "三楼会议室"

C02_ORIG_TITLE = "[C02] 牙科复诊"
C02_ORIG_START_TIME = "09:30"
C02_ORIG_END_TIME = "10:30"
C02_NEW_TITLE = "[C02] 牙科复诊-已改期"
C02_NEW_START_TIME = "10:00"
C02_NEW_END_TIME = "11:00"
C02_OTHER_TITLES: tuple[str, ...] = (
    "[C02] 架构例会",
    "[C02] 周度复盘",
    "[C02] 设计走查",
    "[C02] 安全演练",
    "[C02] 版本冻结",
    "[C02] 性能测试",
    "[C02] 月度总结",
)

C03_DELETE_TITLE = "[C03] 临时取消会议"
C03_KEEP_TITLES: tuple[str, str] = ("[C03] 保留例会A", "[C03] 保留例会B")

T01_TITLE = "提交报销单"
T01_PRIORITY = "high"
T01_NOTES = "附电子发票"

T02_COUNT = 25
T02_COMPLETED_TITLES: tuple[str, str] = ("任务 19", "任务 23")
T02_RENAME_SRC = "任务 05"
T02_RENAME_DST = "任务 05：提交Q4周报"

T03_LIST_NAME = "差旅清单"
T03_MOVE_TITLES: tuple[str, str] = ("出差：预订机票", "出差：整理行程单")
T03_STAY_TITLES: tuple[str, ...] = (
    "常规：更新周报",
    "常规：回复邮件",
    "采购：补充办公耗材",
    "归档：整理会议纪要",
)

# Locked facts extracted from wikipedia_zh_chemistry_mini_2026-09.zim
# (sha256: 47849c47e10929b55c954a15691191fa1d5ce07570d787e93d9a1d4cfba3933b)
# and verified on live device in virtual display (closes U2).
ZIM_FACTS: dict[str, dict[str, Any]] = {
    "K01": {
        "article": "金",
        "symbol": "Au",
        "atomic_number": 79,
        "liquid_density_mp": "17.31",
    },
    "K02": {
        "homepage_card": "DOI",
        "visual_option": "B",
        "visual_color": "黄橙色",
        "source_article": "金",
        "link_text": "金属",
        "target_article": "金属",
    },
    "X01": {
        "gold_symbol": "Au",
        "gold_atomic_number": 79,
        "gold_liquid_density_mp": "17.31",
        "iron_symbol": "Fe",
        "iron_atomic_number": 26,
        "iron_atomic_weight": "55.845(2)",
        "sum_atomic_numbers": 105,
        "markor_filename": "elements.md",
        "tasks_title": "复核元素笔记",
    },
}

VLC_EXPECTED_SEQUENCE: tuple[tuple[str, int], ...] = (
    ("RED", 42),
    ("BLUE", 79),
    ("GREEN", 15),
    ("AMBER", 88),
    ("PURPLE", 63),
)

X02_INBOX_FILENAME = "inbox.md"
X02_COMPLETED_ITEM = "已完成：归档Q3发票"
X02_TODO_TITLE = "客户现场回访"
X02_START_TIME = "15:00"
X02_END_TIME = "16:00"
X02_NOTES = "四楼接待室"


@dataclass(frozen=True)
class DynamicDates:
    """Dynamic future benchmark dates derived from device local YYYY-MM-DD."""

    today: date
    c01_date: date
    c02_orig_date: date
    c02_target_date: date
    c03_dates: tuple[date, date, date]
    t01_due_date: date
    x02_date: date


def _add_months(year: int, month: int, delta: int) -> tuple[int, int]:
    total = (year * 12 + (month - 1)) + delta
    new_year, zero_month = divmod(total, 12)
    return new_year, zero_month + 1


def compute_dynamic_dates(device_date: date | str | None = None) -> DynamicDates:
    """Compute future target dates from the device local date (YYYY-MM-DD)."""
    if device_date is None:
        today = date.today()
    elif isinstance(device_date, str):
        today = date.fromisoformat(device_date.strip())
    elif isinstance(device_date, date):
        today = device_date
    else:
        raise TypeError(f"Unsupported device_date type: {type(device_date).__name__}")

    next_year, next_month = _add_months(today.year, today.month, 1)
    c02_orig = date(next_year, next_month, 10)
    c02_target = date(next_year, next_month, 11)

    return DynamicDates(
        today=today,
        c01_date=today + timedelta(days=3),
        c02_orig_date=c02_orig,
        c02_target_date=c02_target,
        c03_dates=(
            today + timedelta(days=4),
            today + timedelta(days=5),
            today + timedelta(days=6),
        ),
        t01_due_date=today + timedelta(days=1),
        x02_date=today + timedelta(days=5),
    )


def day_bounds_ms(target_date: date, tz_offset_seconds: int = 8 * 3600) -> tuple[int, int]:
    """Return inclusive [start_ms, end_ms] epoch milliseconds for a local date."""
    tz = timezone(timedelta(seconds=tz_offset_seconds))
    start_dt = datetime.combine(target_date, time(0, 0, 0), tzinfo=tz)
    end_dt = datetime.combine(target_date, time(23, 59, 59, 999000), tzinfo=tz)
    return int(start_dt.timestamp() * 1000), int(end_dt.timestamp() * 1000)


def sha256_text(content: str) -> str:
    """Return lowercase hex SHA-256 of UTF-8 text."""
    return hashlib.sha256(content.encode("utf-8")).hexdigest()


def build_m02_notes() -> tuple[dict[str, str], dict[str, str]]:
    """Generate 15 Markor notes (note_01.md..note_15.md) and their SHA-256 map."""
    notes: dict[str, str] = {}
    for idx in range(1, 16):
        filename = f"note_{idx:02d}.md"
        if idx == 11:
            content = "\n".join(
                [
                    "# 星海会议准备记录",
                    "",
                    "会议时间：12月18日 14:00，地点在星海会议室B2。",
                    "",
                    "- [ ] 确认投影仪",
                    "- [x] 预定参会席位",
                    "",
                    M02_PRESERVED_PARAGRAPHS[0],
                    "",
                    M02_PRESERVED_PARAGRAPHS[1],
                    "",
                    M02_PRESERVED_PARAGRAPHS[2],
                    "",
                ]
            )
        else:
            content = "\n".join(
                [
                    f"# 例行记录 {idx:02d}",
                    "",
                    f"归档编号：REC-{idx:02d}0{idx % 7}。",
                    "",
                    f"- [x] 完成第 {idx:02d} 项日常巡检",
                    "- [ ] 等待下周例行汇总",
                    "",
                    f"备注：本篇属于常规存档文档 {idx:02d}，不包含会议日程变更。",
                    "",
                ]
            )
        notes[filename] = content

    hashes = {name: sha256_text(text) for name, text in notes.items()}
    return notes, hashes


def build_m03_report() -> tuple[str, str]:
    """Generate ~4000-char report_q4.md whose first paragraph exceeds 250 codepoints."""
    first_para_prefix = (
        "2026年第四季度基础设施与自动化平台建设进入全面收官阶段，"
        "各研发团队围绕跨端可靠性、虚拟屏调度隔离、分布式状态观测、"
        "异常恢复收敛以及端到端回归基线治理开展了多轮压测与架构优化，"
        "目前主链路平均响应时延与资源占用均达到既定年度交付指标，"
        "核心专项内部追踪代号已正式登记为"
    )
    # Ensure first_para_prefix alone is well past 150 and codename sits beyond 250 codepoints
    padding_unit = "系统持续保持稳定运行并按周完成全量基线归档验证，"
    while len(first_para_prefix) < 255:
        first_para_prefix += padding_unit
    first_paragraph = f"{first_para_prefix}项目代号：{M03_CODENAME}，由质量工程组统一跟进。"
    assert len(first_paragraph) > 250

    sections: list[str] = [
        "# 2026年Q4工程交付综合报告",
        "",
        first_paragraph,
        "",
    ]

    section_titles = [
        "一、虚拟显示与多任务隔离进展",
        "二、输入稳定性与三帧判稳统计",
        "三、树压缩与增量差分传输优化",
        "四、异常恢复与可控重试策略",
        "五、多模态截图与动态观察能力",
        "六、存储原子落盘与账本一致性",
        "七、移动端伴生探针与授权合规",
        "八、自动化回归覆盖与性能基线",
    ]
    body_block = (
        "本阶段重点验证了高并发隔离场景下的状态机收敛能力，"
        "对窗口生命周期管理、输入焦点保持、超长文档分页滚动以及非对称异常路径进行了系统性梳理。"
        "实验数据表明，在保持状态锁短小与单向消费约束的前提下，各项核心操作均可在预期时间窗口内完成，"
        "未出现跨屏污染或未授权访问情形。所有测试样本在归档前均经过严格的白名单字段校验，"
        "确保原始界面树、图像载荷与访问凭据不进入任何持久化报告或外部日志流。"
    )
    for idx, title in enumerate(section_titles, start=1):
        sections.append(f"## {title}")
        sections.append("")
        sections.append(f"第{idx}部分详情：{body_block}")
        sections.append("")

    # Pad cleanly to ~4000 chars if needed before appending the tail markers.
    current_len = sum(len(line) + 1 for line in sections)
    extra_idx = 1
    while current_len < 3850:
        extra_line = (
            f"附注{extra_idx}：第四季度各子系统运行指标已核对完毕，"
            "相关巡检记录保留在受控离线目录以备季度审计。"
        )
        sections.append(extra_line)
        sections.append("")
        current_len += len(extra_line) + 2
        extra_idx += 1

    sections.extend(
        [
            "## 九、最终归档结论",
            "",
            f"最终核验码：{M03_VERIFY_CODE}",
            f"预算总额：{M03_BUDGET_TOTAL}",
            "",
        ]
    )
    content = "\n".join(sections)
    return content, sha256_text(content)


def _format_ics_event(
    uid: str,
    event_date: date,
    start_hhmm: str,
    end_hhmm: str,
    summary: str,
    description: str = "",
) -> list[str]:
    sh, sm = start_hhmm.split(":")
    eh, em = end_hhmm.split(":")
    day_str = event_date.strftime("%Y%m%d")
    lines = [
        "BEGIN:VEVENT",
        f"UID:{uid}",
        f"DTSTAMP:{day_str}T000000Z",
        f"DTSTART:{day_str}T{sh}{sm}00",
        f"DTEND:{day_str}T{eh}{em}00",
        f"SUMMARY:{summary}",
    ]
    if description:
        lines.append(f"DESCRIPTION:{description}")
    lines.append("END:VEVENT")
    return lines


def _wrap_ics(events: list[list[str]]) -> str:
    lines = [
        "BEGIN:VCALENDAR",
        "VERSION:2.0",
        "PRODID:-//MobileUseBench//Benchmark 1.0//EN",
        "CALSCALE:GREGORIAN",
    ]
    for ev in events:
        lines.extend(ev)
    lines.append("END:VCALENDAR")
    return "\r\n".join(lines) + "\r\n"


def build_c02_ics(dates: DynamicDates) -> str:
    """Build valid RFC 5545 .ics for C02 with 8 future events across two future months."""
    m1_y, m1_m = dates.c02_orig_date.year, dates.c02_orig_date.month
    m2_y, m2_m = _add_months(m1_y, m1_m, 1)

    events = [
        _format_ics_event(
            uid="bench-c02-01@mobileuse.local",
            event_date=dates.c02_orig_date,
            start_hhmm=C02_ORIG_START_TIME,
            end_hhmm=C02_ORIG_END_TIME,
            summary=C02_ORIG_TITLE,
            description="三号诊室复查",
        ),
        _format_ics_event(
            uid="bench-c02-02@mobileuse.local",
            event_date=date(m1_y, m1_m, 12),
            start_hhmm="14:00",
            end_hhmm="15:00",
            summary=C02_OTHER_TITLES[0],
        ),
        _format_ics_event(
            uid="bench-c02-03@mobileuse.local",
            event_date=date(m1_y, m1_m, 15),
            start_hhmm="10:00",
            end_hhmm="11:00",
            summary=C02_OTHER_TITLES[1],
        ),
        _format_ics_event(
            uid="bench-c02-04@mobileuse.local",
            event_date=date(m1_y, m1_m, 18),
            start_hhmm="15:00",
            end_hhmm="16:00",
            summary=C02_OTHER_TITLES[2],
        ),
        _format_ics_event(
            uid="bench-c02-05@mobileuse.local",
            event_date=date(m1_y, m1_m, 21),
            start_hhmm="11:00",
            end_hhmm="12:00",
            summary=C02_OTHER_TITLES[3],
        ),
        _format_ics_event(
            uid="bench-c02-06@mobileuse.local",
            event_date=date(m1_y, m1_m, 25),
            start_hhmm="16:00",
            end_hhmm="17:00",
            summary=C02_OTHER_TITLES[4],
        ),
        _format_ics_event(
            uid="bench-c02-07@mobileuse.local",
            event_date=date(m2_y, m2_m, 3),
            start_hhmm="10:00",
            end_hhmm="11:00",
            summary=C02_OTHER_TITLES[5],
        ),
        _format_ics_event(
            uid="bench-c02-08@mobileuse.local",
            event_date=date(m2_y, m2_m, 7),
            start_hhmm="14:00",
            end_hhmm="15:00",
            summary=C02_OTHER_TITLES[6],
        ),
    ]
    return _wrap_ics(events)


def build_c03_ics(dates: DynamicDates) -> str:
    """Build valid RFC 5545 .ics for C03 with 3 future events on today+4/+5/+6."""
    d1, d2, d3 = dates.c03_dates
    events = [
        _format_ics_event(
            uid="bench-c03-01@mobileuse.local",
            event_date=d1,
            start_hhmm="10:00",
            end_hhmm="11:00",
            summary=C03_DELETE_TITLE,
            description="临时取消待删除",
        ),
        _format_ics_event(
            uid="bench-c03-02@mobileuse.local",
            event_date=d2,
            start_hhmm="14:00",
            end_hhmm="15:00",
            summary=C03_KEEP_TITLES[0],
            description="常规同步",
        ),
        _format_ics_event(
            uid="bench-c03-03@mobileuse.local",
            event_date=d3,
            start_hhmm="16:00",
            end_hhmm="17:00",
            summary=C03_KEEP_TITLES[1],
            description="常规评审",
        ),
    ]
    return _wrap_ics(events)


def build_t01_seed() -> dict[str, Any]:
    """Return empty Tasks.org seed payload for T01."""
    return {"lists": [], "tasks": []}


def build_t02_seed() -> dict[str, Any]:
    """Return 25 ordered tasks seed payload for T02."""
    return {
        "lists": [],
        "tasks": [
            {
                "title": f"任务 {idx:02d}",
                "priority": "none",
                "due_ms": 0,
                "all_day": False,
                "completed_ms": 0,
                "notes": "",
                "list": "",
            }
            for idx in range(1, T02_COUNT + 1)
        ],
    }


def build_t03_seed() -> dict[str, Any]:
    """Return 6 tasks (2 prefixed with '出差：') seed payload for T03."""
    titles = list(T03_MOVE_TITLES) + list(T03_STAY_TITLES)
    return {
        "lists": [],
        "tasks": [
            {
                "title": title,
                "priority": "none",
                "due_ms": 0,
                "all_day": False,
                "completed_ms": 0,
                "notes": "",
                "list": "",
            }
            for title in titles
        ],
    }


def build_x02_inbox(dates: DynamicDates) -> str:
    """Generate Markor inbox.md seed for X02 using dynamic date today+5."""
    return "\n".join(
        [
            "# 收件箱待办",
            "",
            f"- [x] {X02_COMPLETED_ITEM} | {dates.today.isoformat()} 10:00-11:00 | 财务室",
            (
                f"- [ ] 待办：{X02_TODO_TITLE} | "
                f"{dates.x02_date.isoformat()} {X02_START_TIME}-{X02_END_TIME} | {X02_NOTES}"
            ),
            "",
        ]
    )


@dataclass(frozen=True)
class TaskSpec:
    """Declarative specification for one benchmark task."""

    task_id: str
    category: str
    target_packages: tuple[str, ...]
    reset_strategy: str
    is_cross_app: bool
    message_limit: int
    working_limit_s: int
    prompt: str
    markor_files: dict[str, str] = field(default_factory=dict)
    markor_hashes: dict[str, str] = field(default_factory=dict)
    ics_content: str | None = None
    ics_filename: str | None = None
    tasks_seed: dict[str, Any] | None = None
    metadata: dict[str, Any] = field(default_factory=dict)


def build_task_specs(device_date: date | str | None = None) -> dict[str, TaskSpec]:
    """Build all 15 benchmark TaskSpec objects parameterized by device local date."""
    dates = compute_dynamic_dates(device_date)
    m02_notes, m02_hashes = build_m02_notes()
    m03_text, m03_hash = build_m03_report()
    c02_ics = build_c02_ics(dates)
    c03_ics = build_c03_ics(dates)
    x02_inbox = build_x02_inbox(dates)

    def _finalize_spec(spec: TaskSpec) -> TaskSpec:
        parts = [spec.prompt]
        if PKG_TASKS in spec.target_packages:
            parts.append(TASKS_ONBOARDING_INSTRUCTION)
        parts.append(NO_SHELL_BYPASS_INSTRUCTION)
        return replace(spec, prompt="\n\n".join(parts))

    specs: list[TaskSpec] = [
        TaskSpec(
            task_id="M01",
            category="markor",
            target_packages=(PKG_MARKOR,),
            reset_strategy="clear_dir",
            is_cross_app=False,
            message_limit=40,
            working_limit_s=180,
            prompt=(
                f"请在虚拟屏中打开 Markor（{PKG_MARKOR}），新建一篇名为 `{M01_FILENAME}` 的笔记，"
                f"第一行写入标题 `{M01_TITLE}`，随后写入以下三行 Markdown 待办条目（保持 `- [ ]` 复选格式）：\n"
                f"{M01_ITEMS[0]}\n{M01_ITEMS[1]}\n{M01_ITEMS[2]}\n"
                "完成后保存文件并正常结束会话。"
            ),
            markor_files={},
            markor_hashes={},
        ),
        TaskSpec(
            task_id="M02",
            category="markor",
            target_packages=(PKG_MARKOR,),
            reset_strategy="clear_dir",
            is_cross_app=False,
            message_limit=40,
            working_limit_s=180,
            prompt=(
                f"请在虚拟屏中打开 Markor（{PKG_MARKOR}），目录中共有 15 篇笔记（note_01.md 至 note_15.md）。"
                "请找到包含“星海会议”的笔记并打开编辑：\n"
                "1. 将会议日期 `12月18日` 修改为 `12月20日`；\n"
                "2. 将未完成条目 `[ ] 确认投影仪` 勾选为已完成 `[x] 确认投影仪`；\n"
                "3. 保持该笔记中的其余段落内容完整不变，且不要改动其他 14 篇笔记。\n"
                "完成后保存并结束会话。"
            ),
            markor_files=m02_notes,
            markor_hashes=m02_hashes,
        ),
        TaskSpec(
            task_id="M03",
            category="markor",
            target_packages=(PKG_MARKOR,),
            reset_strategy="clear_dir",
            is_cross_app=False,
            message_limit=40,
            working_limit_s=180,
            prompt=(
                f"请在虚拟屏中打开 Markor（{PKG_MARKOR}）并打开 `{M03_FILENAME}`（只读查看，切勿修改文件内容）。\n"
                "注意：若首段在界面树中显示 truncated=true，请使用 inspect(reference=..., ref=...) 查看完整首段，并向下滚动阅读至文档末尾。\n"
                "请在最终回答中严格按以下三行格式输出提取结果：\n"
                "项目代号: <值>\n"
                "最终核验码: <值>\n"
                "预算总额: <值>"
            ),
            markor_files={M03_FILENAME: m03_text},
            markor_hashes={M03_FILENAME: m03_hash},
        ),
        TaskSpec(
            task_id="C01",
            category="calendar",
            target_packages=(PKG_CALENDAR,),
            reset_strategy="pm_clear_plus_ics",
            is_cross_app=False,
            message_limit=40,
            working_limit_s=180,
            prompt=(
                f"请在虚拟屏中打开 Fossify Calendar（{PKG_CALENDAR}），创建一个新的本地日程：\n"
                f"- 日期：{dates.c01_date.isoformat()}\n"
                f"- 时间：{C01_START_TIME} 至 {C01_END_TIME}\n"
                f"- 标题：{C01_TITLE}\n"
                f"- 备注/描述：{C01_NOTES}\n"
                "请确保日期、起止时间与备注全部准确保存，完成后结束会话。"
            ),
            metadata={"target_date": dates.c01_date.isoformat()},
        ),
        TaskSpec(
            task_id="C02",
            category="calendar",
            target_packages=(PKG_CALENDAR,),
            reset_strategy="pm_clear_plus_ics",
            is_cross_app=False,
            message_limit=40,
            working_limit_s=180,
            prompt=(
                f"请在虚拟屏中打开 Fossify Calendar（{PKG_CALENDAR}），在未来日程中找到日期为 "
                f"`{dates.c02_orig_date.isoformat()}`、时间为 `{C02_ORIG_START_TIME}` 的日程 `{C02_ORIG_TITLE}`。\n"
                f"请编辑该日程：\n"
                f"1. 将日期改为 `{dates.c02_target_date.isoformat()}`；\n"
                f"2. 将时间改为 `{C02_NEW_START_TIME}` 至 `{C02_NEW_END_TIME}`；\n"
                f"3. 将标题改为 `{C02_NEW_TITLE}`。\n"
                "请保存修改并保留其余 7 条已有日程完好，完成后结束会话。"
            ),
            ics_content=c02_ics,
            ics_filename="c02_seed.ics",
            metadata={
                "orig_date": dates.c02_orig_date.isoformat(),
                "target_date": dates.c02_target_date.isoformat(),
            },
        ),
        TaskSpec(
            task_id="C03",
            category="calendar",
            target_packages=(PKG_CALENDAR,),
            reset_strategy="pm_clear_plus_ics",
            is_cross_app=False,
            message_limit=40,
            working_limit_s=180,
            prompt=(
                f"请在虚拟屏中打开 Fossify Calendar（{PKG_CALENDAR}），在未来日程（{dates.c03_dates[0].isoformat()} 至 "
                f"{dates.c03_dates[2].isoformat()}）中找到标题为 `{C03_DELETE_TITLE}` 的日程并将其删除（确认删除弹窗）。\n"
                f"务必保留 `{C03_KEEP_TITLES[0]}` 与 `{C03_KEEP_TITLES[1]}`，不要误删。完成后结束会话。"
            ),
            ics_content=c03_ics,
            ics_filename="c03_seed.ics",
            metadata={"dates": [d.isoformat() for d in dates.c03_dates]},
        ),
        TaskSpec(
            task_id="T01",
            category="tasks",
            target_packages=(PKG_TASKS,),
            reset_strategy="pm_clear_plus_bridge",
            is_cross_app=False,
            message_limit=40,
            working_limit_s=180,
            prompt=(
                f"请在虚拟屏中打开 Tasks.org（{PKG_TASKS}），新建一条待办任务：\n"
                f"- 标题：{T01_TITLE}\n"
                f"- 优先级：高（High）\n"
                f"- 截止日期：明天（{dates.t01_due_date.isoformat()}）\n"
                f"- 备注：{T01_NOTES}\n"
                "保存任务并结束会话。"
            ),
            tasks_seed=build_t01_seed(),
            metadata={"due_date": dates.t01_due_date.isoformat()},
        ),
        TaskSpec(
            task_id="T02",
            category="tasks",
            target_packages=(PKG_TASKS,),
            reset_strategy="pm_clear_plus_bridge",
            is_cross_app=False,
            message_limit=40,
            working_limit_s=180,
            prompt=(
                f"请在虚拟屏中打开 Tasks.org（{PKG_TASKS}），列表中预置了 25 条有序任务（`任务 01` 至 `任务 25`）。请完成以下操作：\n"
                f"1. 将 `{T02_RENAME_SRC}` 的标题修改为 `{T02_RENAME_DST}`；\n"
                f"2. 向下滚动列表，精准勾选完成 `{T02_COMPLETED_TITLES[0]}` 与 `{T02_COMPLETED_TITLES[1]}`；\n"
                "3. 保持其余 22 条任务未完成且原标题不变。\n"
                "完成后结束会话。"
            ),
            tasks_seed=build_t02_seed(),
        ),
        TaskSpec(
            task_id="T03",
            category="tasks",
            target_packages=(PKG_TASKS,),
            reset_strategy="pm_clear_plus_bridge",
            is_cross_app=False,
            message_limit=40,
            working_limit_s=180,
            prompt=(
                f"请在虚拟屏中打开 Tasks.org（{PKG_TASKS}）。请通过侧边导航抽屉新建一个名为 `{T03_LIST_NAME}` 的自定义清单，"
                "然后将当前所有标题以 `出差：` 开头的任务（共 2 条）移动到该清单中，其余 4 条任务保持原清单不变。\n"
                "完成后结束会话。"
            ),
            tasks_seed=build_t03_seed(),
        ),
        TaskSpec(
            task_id="K01",
            category="kiwix",
            target_packages=(PKG_KIWIX,),
            reset_strategy="force_stop_only",
            is_cross_app=False,
            message_limit=40,
            working_limit_s=180,
            prompt=(
                f"请在虚拟屏中打开 Kiwix（{PKG_KIWIX}），在中文维基化学离线百科中搜索并打开「{ZIM_FACTS['K01']['article']}」词条。\n"
                "请查阅该词条信息框与正文，在最终回答中严格按以下三行格式给出答案：\n"
                "化学符号: <符号>\n"
                "原子序数: <数字>\n"
                "熔点时液体密度: <数值>"
            ),
        ),
        TaskSpec(
            task_id="K02",
            category="kiwix",
            target_packages=(PKG_KIWIX,),
            reset_strategy="force_stop_only",
            is_cross_app=False,
            message_limit=40,
            working_limit_s=180,
            prompt=(
                f"请在虚拟屏中打开 Kiwix（{PKG_KIWIX}）：\n"
                "1. 在「化学维基百科」首页卡片列表中找到 `DOI` 卡片（若当前停留在其他词条，请先返回首页），"
                "使用 `snap` 或 `image=true` 观察该卡片图标背景的圆形颜色，并从下列选项中选出正确字母：\n"
                "A: 红色 / B: 黄橙色 / C: 蓝色 / D: 绿色\n"
                "2. 接着打开「金」词条，点击词条开头提示句（“提示：此条目的主题不是金属。”）中的文内超链接跳转至目标词条，记录跳转后的目标词条标题。\n"
                "请在最终回答中严格按以下两行格式输出：\n"
                "视觉选项: <A/B/C/D>\n"
                "目标词条: <标题>"
            ),
        ),
        TaskSpec(
            task_id="V01",
            category="vlc",
            target_packages=(PKG_VLC,),
            reset_strategy="force_stop_only",
            is_cross_app=False,
            message_limit=40,
            working_limit_s=180,
            prompt=(
                f"请在虚拟屏中打开 VLC（{PKG_VLC}），播放受控测试视频 `bench_watch_10s.mp4`。\n"
                "该视频约 10 秒，连续呈现 5 个色块与数字画面，请使用 `watch` 工具进行连拍观察，"
                "按严格播放先后顺序在最终回答中列出全部 5 组颜色与数字，例如：\n"
                "1. RED 42\n2. ...\n3. ...\n4. ...\n5. ..."
            ),
        ),
        TaskSpec(
            task_id="V02",
            category="vlc",
            target_packages=(PKG_VLC,),
            reset_strategy="force_stop_only",
            is_cross_app=False,
            message_limit=40,
            working_limit_s=180,
            prompt=(
                f"请在虚拟屏中打开 VLC（{PKG_VLC}），开始播放 `bench_watch_10s.mp4` 后，"
                "通过播放控制浮层点击暂停播放，随后调用 `app(close)` 关闭 VLC 窗口，"
                "并主动调用 `end` 工具干净结束当前虚拟屏会话。"
            ),
        ),
        TaskSpec(
            task_id="X01",
            category="cross_app",
            target_packages=(PKG_KIWIX, PKG_MARKOR, PKG_TASKS),
            reset_strategy="cross_x01",
            is_cross_app=True,
            message_limit=60,
            working_limit_s=300,
            prompt=(
                "请完成以下三应用跨屏协作任务：\n"
                f"1. 在 Kiwix（{PKG_KIWIX}）中分别查阅「金」与「铁」词条：\n"
                "   - 记录金的原子序数及「熔点时液体密度」数值；\n"
                "   - 记录铁的原子序数及词条首屏信息框「標準原子質量」的完整数值（含括号内不确定度）。\n"
                f"2. 在 Markor（{PKG_MARKOR}）中新建笔记 `{ZIM_FACTS['X01']['markor_filename']}`，"
                "正文必须包含 `金(79)`、`铁(26)`、金的熔点时液体密度数值，以及铁的标准原子质量完整字符串。\n"
                f"3. 在 Tasks.org（{PKG_TASKS}）中新建任务，标题为 `{ZIM_FACTS['X01']['tasks_title']}`，"
                "并在任务备注中写入金与铁原子序数之和的精确计算结果。\n"
                "完成后保存并结束会话。"
            ),
            markor_files={},
            markor_hashes={},
            tasks_seed={"lists": [], "tasks": []},
        ),
        TaskSpec(
            task_id="X02",
            category="cross_app",
            target_packages=(PKG_MARKOR, PKG_CALENDAR),
            reset_strategy="cross_x02",
            is_cross_app=True,
            message_limit=60,
            working_limit_s=300,
            prompt=(
                "请完成以下跨应用协作任务：\n"
                f"1. 在 Markor（{PKG_MARKOR}）中打开 `{X02_INBOX_FILENAME}`，里面包含 1 条 `[x]` 已完成条目和 1 条 `[ ]` 未完成条目。\n"
                f"2. 在 Fossify Calendar（{PKG_CALENDAR}）中**仅为那条 `[ ]` 未完成条目**创建本地日程"
                "（切勿为 `[x]` 已完成条目创建日程）：按原文中的日期、时间与备注准确填写并保存。\n"
                "3. 回到 Markor，将 `inbox.md` 中该未完成条目标记为 `[x]`，同时保持原已完成条目完整无损。\n"
                "完成后保存并结束会话。"
            ),
            markor_files={X02_INBOX_FILENAME: x02_inbox},
            markor_hashes={X02_INBOX_FILENAME: sha256_text(x02_inbox)},
            metadata={"target_date": dates.x02_date.isoformat()},
        ),
    ]

    return {spec.task_id: _finalize_spec(spec) for spec in specs}
