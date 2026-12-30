<p align="right">English · <a href="README.zh-CN.md">简体中文</a></p>

<div align="center">
  <h1><img src="assets/banner.svg" alt="mobile-use-vnext" width="100%"></h1>
  <strong>Your AI uses your phone. So can you.</strong>
  <p>Give your agent an Android workspace of its own, right on your phone.</p>

[![Release](https://img.shields.io/github/v/release/malyjacob/mobile-use-vnext?style=flat-square&color=2563eb)](https://github.com/malyjacob/mobile-use-vnext/releases)
![Android](https://img.shields.io/badge/Android-16%2B%20%7C%20ARM64-16845b?style=flat-square)
![MCP](https://img.shields.io/badge/MCP-Streamable%20HTTP-7c3aed?style=flat-square)
[![License](https://img.shields.io/badge/license-MIT-2563eb?style=flat-square)](LICENSE)
[![Stance](https://img.shields.io/badge/Anthropic%20models-not%20welcome-b91c1c?style=flat-square)](NO-ANTHROPIC.md)

[APK](https://github.com/malyjacob/mobile-use-vnext/releases) · [Demos](#demos) · [Quick start](#quick-start) · [Tools](#tools) · [Docs](#documentation)

</div>

**Where can you spend a weekend for ¥700, within two hours of home?** Ask in RikkaHub, then switch apps. Your agent reads four Markor notes on a virtual display, writes a comparison, hands the report back to your main screen and sends a notification.

<p align="center">
  <a href="assets/demos/weekend-wide-en.mp4"><img src="assets/demos/weekend-en.webp" width="800" alt="RikkaHub starts a trip comparison, Markor opens on the virtual display, and the report and notification return to the main screen"></a>
</p>

<p align="center"><strong>41-second demo</strong> · <a href="assets/demos/weekend-wide-en.mp4">Landscape</a> · <a href="assets/demos/weekend-vertical-en.mp4">Portrait</a> · <a href="#try-the-trip-planner">Try it</a></p>

One signed APK runs the Android interaction engine and MCP server on your phone. Bring your own agent and model. [Shizuku](https://shizuku.rikka.app/) in Shell mode works without root. With a mobile client, you can leave your computer off.

## Demos

Watch a script scroll through Settings and enter `2026 + 365` in Calculator via the HTTP API. On the main screen, you can move the controls, resize the preview or tap **Stop**.

<table>
  <tr>
    <th width="33%" align="center">Controls</th>
    <th width="33%" align="center">Preview</th>
    <th width="33%" align="center">STOP</th>
  </tr>
  <tr>
    <td align="center">
      <a href="assets/demos/overlay-en.mp4"><img src="assets/demos/overlay.webp" alt="Drag the floating button and dock it at the edge" width="246"><br>▶ 18 s</a>
    </td>
    <td align="center">
      <a href="assets/demos/preview-en.mp4"><img src="assets/demos/preview.webp" alt="Resize the window and watch Calculator in full screen" width="246"><br>▶ 18 s</a>
    </td>
    <td align="center">
      <a href="assets/demos/stop-en.mp4"><img src="assets/demos/stop.webp" alt="Stop the session from the preview window" width="246"><br>▶ 11 s</a>
    </td>
  </tr>
</table>

Select a clip for the MP4 with English captions. The full-screen calculation plays at 2× speed. STOP runs in real time.

## Quick start

[▶ Tour the control app (25 s)](assets/demos/control-en.mp4) to see where to choose a display, find the MCP address and check service status.

You'll need an **ARM64 phone running Android 16 or later** (API 36+), Shizuku, and a client that supports Streamable HTTP MCP with custom headers. [Step-by-step setup guide in Chinese](docs/quickstart.md)

### 1. Set up the phone

1. Start Shizuku using wireless debugging or root. Check that Shizuku reports it's running.
2. Install `control.apk` from [GitHub Releases](https://github.com/malyjacob/mobile-use-vnext/releases). Open **Mobile Use 控制**, grant Shizuku access and enable control notifications (控制通知).
3. Select virtual display (虚拟屏). When the connection card (接入信息) shows 服务就绪, copy the access token (接入密钥) into your client's private settings.

### 2. Connect your agent

Choose **Streamable HTTP**. Your client must support custom headers and omit `Origin`. The release APK rejects requests carrying `Origin` (403).

- **On the phone** (e.g. RikkaHub), connect directly to `http://127.0.0.1:18882/mcp`.
- **On desktop**, connect the phone via USB, authorize ADB and run the command below. Then connect to `http://127.0.0.1:18883/mcp`.

```sh
adb forward tcp:18883 tcp:18882
```

Add this header to either connection, replacing `<TOKEN>` with the phone's access token. Keep it out of prompts and screenshots.

```http
Authorization: Bearer <TOKEN>
```

<details>
<summary>Desktop MCP configuration and direct HTTP access</summary>

For clients that use `mcpServers`, adapt the field names to your client.

```json
{
  "mcpServers": {
    "mobile-use-vnext": {
      "url": "http://127.0.0.1:18883/mcp",
      "headers": { "Authorization": "Bearer <TOKEN>" }
    }
  }
}
```

For direct HTTP, send `POST /api/<tool>` to `http://127.0.0.1:18880` on the phone. On desktop, run `adb forward tcp:18881 tcp:18880` and use `http://127.0.0.1:18881`. Include the same Bearer header and `X-Mobile-Use-Contract: 67`. See the [HTTP contract](docs/interface.md).

</details>

### 3. Explore Settings

If Settings is open on your main screen, go to the home screen first. Then try this prompt.

> Call `status({})` first. Only call `start({})` if `can_start=true`. Open Settings on the virtual display and list the main categories you see. Return any borrowed tasks before ending the session. Don't change any settings. If you can't start, tell me why.

A new virtual display can be blank until the first app opens. Enable 虚拟屏实时预览 to watch. If the connection fails, check the [runbook](docs/runbook.md).

Floating preview requires overlay permission. Enable the separate message notification channel for pop-up alerts.

## Example prompts

### Try the trip planner

1. [Download the four sample notes](assets/demos/WeekendLab.zip). Extract the `WeekendLab` folder into Markor’s notebook directory. The notes are in Chinese and use fictional itineraries and prices. Back up and rename any existing folder or report with the same name first.
2. Select virtual display mode in the control app and connect RikkaHub to the on-device MCP endpoint. Check that Markor can open the four notes, then start a new chat in RikkaHub.
3. Send the prompt below. Once the task starts, switch apps and follow progress in the floating preview. After the notification arrives, look for `WeekendLab/周末去哪儿.md`. Switch back to Markor from Recents if needed.

<details>
<summary>Copy the prompt (English translation of the recorded task)</summary>

I want to take a two-day weekend trip. My budget is ¥700 for one person, and I can travel up to two hours each way.

Compare the four travel notes for Hangzhou, Suzhou, Nanjing and Shanghai in Markor’s WeekendLab folder. Pick the cheapest trip that meets both limits.

Use the mobile-use virtual display to operate the phone. Do everything through the app interfaces.

Open each note and check the one-way travel time and round-trip fare near the top, the cost of one night’s stay in the middle, and the total for tickets and activities plus the verification phrase at the end.

Return to WeekendLab in Markor and create a Markdown note named “周末去哪儿”. Write only to this new file. Add the extension only once.

Start with the recommended city, the total, the remaining budget and your reasoning. For each city, show the calculation, one-way travel time, verification phrase and whether it qualifies. Finish with a two-day itinerary for the recommended city.

Save the note and leave it open at the top of the report.

Hand the Markor task containing the report back to the main screen.

Once you’ve confirmed the handoff, use notify to send me a short message in Chinese with the recommendation and the report’s location. Then call end to close the session and reply with the result in this chat.

If you can’t finish a step, tell me how far you got. Only report what you actually completed.

</details>

<details>
<summary>Check the result</summary>

Suzhou takes 90 minutes each way. The ¥180 round trip, ¥260 room and ¥160 in admission fees and activities total ¥600, leaving ¥100. Hangzhou also qualifies at exactly ¥700. Nanjing takes 180 minutes each way, and Shanghai costs ¥790. Check that the four original notes are unchanged.

</details>

### More ways to work together

Already on the page you need? Ask your agent to move the open task to the virtual display with `app(kind="claim")`. It can send a `notify` message when it needs you and return the task with `app(kind="handoff")`. Your current app stays in front by default. Switch back from Recents when ready.

| Task | Try asking your agent |
| --- | --- |
| Compare products | Take over the shopping list I have open. Compare the unit prices of the first three items and return the list to me. Don't place an order. |
| Prepare a form | Fill in the open form using the details I provided. Leave unknown fields blank and return it for review without submitting. |
| Pause for input | If the app asks me to sign in, hand it back and notify me. Wait for my go-ahead before continuing. |
| Work in the background | Open my notes on the virtual display. Summarize today's to-do list, notify me when you're done and end the session. |

Results depend on your agent, model and app. Android and the app decide how much page state survives a move between displays.

## How it works

*Less context. Fewer round trips. More reliable Android actions.*

### Smaller updates after each action

The agent sees a compact tree of controls with short references like `n11`. A card can carry the title and still have a separate, unlabeled button. Check that button with `inspect` on the same observation before using it. This also shows the original text and any resource names omitted from the compact tree.

For visual details, `snap` can capture the screen, a node, a rectangle, or the top, middle, or bottom band. For example, `{"reference":"O1","node":"n2","strict":true}` checks that the item is still in place before capturing its original area.

For taps, check the control and its label together. On any node row, including an update, `tap` with no `tap_confidence` means `native`. The app advertises a click on a `declared` target. Layout evidence supports an `inferred` target, for example an icon and counter beside two similar buttons. You can target any of them directly or use normal bubbling. Check the resulting state before repeating a tap. A label with no tap of its own has no grade.

<details>
<summary>How to read full, delta and matched_base</summary>

Each delta uses the original full tree named by `base`. Keep that full tree. If you no longer have it, request `observe(full=true)`.

In these three excerpts, the first observation lists seven playlists. The second selects “Morning run”, moves “Reading” under “Favorites” and removes “Travel”. The third returns to the original list.

```text
obs O4821_72 fg=com.example.music#177 at=22:05:11

tree v8 full

n1 root 0,0,1080,2400
 n10 group "Playlists"
  n11 button "Morning run"
  n12 button "Reading"
  n13 button "Travel"
  n14 button "Bedtime"
  n15 button "Commute"
  n16 button "Afternoon"
  n17 button "Workout"
end tree
```

```text
obs O4821_73 fg=com.example.music#177 at=22:05:12

tree v8 delta base=O4821_72

updates
 n11 button "Morning run" selected=true

children n10
 rest - n12 n13
 n20 group "Favorites"
  refs n12
  n21 button "Study"
end tree
```

```text
obs O4821_74 fg=com.example.music#177 at=22:05:14 tree_change=matched_base

tree v8 delta base=O4821_72

end tree
```

Each row in `updates` replaces all of that node’s own fields. A `children` block gives the final order. `rest - n12 n13` keeps the other children of `n10` in order, and `refs n12` places “Reading” under `n20`.

The empty delta in `O4821_74` refers to `O4821_72` again. “Morning run” is unselected and “Travel” is back. Here `matched_base` means the action returned to a known tree. Use the latest ready observation for input.

The engine considers one active baseline and up to four other full trees less than 180 seconds old. It chooses a delta only when its text is smaller than 80% of the corresponding full tree. See the [tree format](docs/mcp.md#33-树块).

</details>

### Fewer trips between the model and the phone

| Goal | Tool |
| --- | --- |
| Fill a field | `act` with `text` focuses the field if needed, writes and reads back the value without submitting by default (omit `submit`). Set `submit` to `"n..."` for a visible button or `"enter_key"` for a single-line Enter-submit field. |
| Scroll a list | Give `act` a container, direction and distance such as `half`. It reports whether it observed movement. |
| Wait for results | `wait_for` and `inspect` find the same compact objects by text, role, action and state. Wait for a match, absence, a unique target, stability or a set duration. |
| Tap and wait for the next screen | Add `wait_for` to `act` to check a page condition after the action is confirmed. The default wait is 5 seconds. Add `image=true` for a screenshot of the final page. |
| Catch a brief animation | `act(watch=...)` can return a contact sheet of 2–12 frames alongside the final observation. Omit `wait_for` and `image=true` when using `watch`. |

<details>
<summary>Example MCP arguments for opening Search and waiting for its input field</summary>

Pass these arguments to `act` if `n6` opens Search and the field itself displays “Search”. Replace the observation ID and button reference with those from the current tree.

```json
{
  "reference": "O4821_72",
  "kind": "tap", "target": {"ref": "n6"},
  "wait_for": {
    "target": {"text": "Search", "role": "input", "action": "text"},
    "until": "unique"
  }
}
```

A match can predate the tap. If `wait.trigger=timeout`, check the returned page. If it is still loading, use standalone `wait_for` with the new observation ID and an explicit `timeout_s`. Never repeat the tap solely because the wait timed out.

</details>

<details>
<summary>Example MCP arguments for filling a field without submitting</summary>

Pass these arguments to `act`, replacing the observation ID and field reference with those from your current tree. Add `"submit": "n..."` (visible button ref) or `"submit": "enter_key"` (single-line Enter-submit fields only) when you want to submit after writing.

```json
{
  "reference": "O4821_72",
  "kind": "text",
  "target": { "ref": "n2" },
  "text": "Bluetooth"
}
```

</details>

### When the screen changes mid-task

The engine rechecks the target before sending a touch. Once an action claims an observation (`O`), the next action needs a fresh one. Reusing the same operation ID (`P`) cannot dispatch the action twice.

A failed follow-up observation doesn't undo a confirmed action. If execution is `uncertain`, check `status` or observe the screen before trying again. Follow `recovery` guidance when available.

<details>
<summary>What if the text was written but submission failed?</summary>

When submission was requested but never dispatched, the result can include these lines.

```text
result v4 err op=P7391_16 outcome=partial
text_input write=executed submit=not_executed
```

Check the new observation before deciding whether to submit. Don't type the text again.

</details>

## Architecture

```mermaid
flowchart TB
  Phone["Phone client"] --> MCP
  Desktop["Desktop client"] -->|adb forward| MCP
  subgraph APK["Android · control.apk"]
    MCP["Streamable HTTP MCP"] --> API["HTTP API"]
    UI["Control app · Preview · STOP"] --> API
    API --> Engine["Go engine · Sessions and actions"]
    Engine --> Device["Shizuku + uiautomator"]
  end
  Device --> Virtual["Virtual display"]
  Device --> Main["Main screen"]
  Virtual <-->|claim / handoff| Main
```

## Tools

MCP and `POST /api/<tool>` expose the same 14 tools.

| Purpose | Tools |
| --- | --- |
| Read the screen and wait for changes | `observe`, `inspect`, `snap`, `watch`, `wait_for` |
| Interact with the UI or run a command | `act`, `shell` |
| Manage app tasks and send notifications | `app`, `notify` |
| Manage sessions and troubleshoot | `start`, `status`, `keepalive`, `end`, `diagnose` |

## Safety and limits

- **Stop at any time** from the control app, notification or optional floating overlay. STOP immediately blocks new actions and starts cleanup. Commands already sent to Android may still finish.
- Use a trusted client. Both services listen on `127.0.0.1`. The token grants access to powerful tools including `shell`. Reconnect and refresh the tool list after rotating the token or upgrading the APK.
- By default, opening the home screen checks GitHub for a new release at most once every 24 hours. Tap the app name to open [About (关于)](docs/quickstart.md#如何更新控制-app) to turn off automatic checks or check manually. The APK downloads only when you choose **后台下载**. The app prompts you to install when no session is running.
- Return borrowed tasks with `handoff` before ending a session. By default, `end` refuses while a borrowed task remains on the virtual display.

## FAQ

**Does it include an AI model?**

You supply the model and agent. The APK provides the Android tools. A phone-based MCP client can connect without a computer.

**Does screen content leave the phone?**

The engine runs locally. It returns UI text and requested images to your client. Whether the client forwards them to a cloud model depends on your configuration.

**Can I tap inside the preview?**

The preview is read-only. Ask the agent to hand the task back for manual input. A notification carries no read receipt, so tell the agent when you're ready to continue.

## Documentation

The [agent playbook](skills/mobile-use/SKILL.md) is in English. The guides below are in Chinese.

- [Setup](docs/quickstart.md) · [Agent integration](docs/integration.md) · [Troubleshooting](docs/runbook.md)
- [MCP](docs/mcp.md) · [HTTP contract](docs/interface.md) · [Go client](docs/client.md)
- [Architecture](docs/architecture.md) · [Control protocol](docs/control-protocol.md) · [Phone operations](docs/phone-operations.md)
- [Build and release](docs/release.md) · [Version source](release/versions.json) · [Engineering decisions](maintenance/decisions.md)
- [E2E benchmark guide](docs/benchmark.md) covers 15 automatically scored tasks across five open-source apps on the virtual display.

## License

[MIT](LICENSE). Third-party components retain their respective licenses.
See our [stance statement](NO-ANTHROPIC.md): harnesses such as Claude Code are welcome; Anthropic models are not. (Stance only; does not modify the MIT license.)
