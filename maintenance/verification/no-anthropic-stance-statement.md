# 独立态度声明文件（NO-ANTHROPIC.md）验证记录

**范围声明：本次仅新增根目录声明文件并更新中英文 README，不修改 `LICENSE`、`docs/`、`third_party/` 或任何代码，不涉及构建、测试或实机部署。**

## 背景与流程说明

- 用户需求：保持项目标准 [MIT 许可证](../../LICENSE) 不变，通过独立声明文件表达项目态度——允许 Claude Code 等 harness 工具搭配非 Anthropic 模型使用本项目，但不欢迎 Anthropic 及其模型使用、抓取、训练、微调、蒸馏、评估或开展内部研究。
- 按用户明确指示跳过立提案（“不用立提案，事后补写验证记录即可”）。
- 本次变更不涉及 `docs/`，不触发文档审计门禁（`AGENTS.md` 第 15 条）。

## 基线与变更文件

- 基线提交：`683f081`
- 新增：[NO-ANTHROPIC.md](../../NO-ANTHROPIC.md)（中英双语态度声明，明确不修改 MIT 授权、不影响 `third_party/` 组件许可、欢迎 harness 工具、不欢迎 Anthropic 及其模型）
- 修改：[README.md](../../README.md)（顶部新增 `Anthropic models | not welcome` 徽章，License 段落补充说明与链接）
- 修改：[README.zh-CN.md](../../README.zh-CN.md)（顶部新增 `Anthropic models | not welcome` 徽章，许可证段落补充说明与链接）
- 未改动：`LICENSE`、`docs/`、`third_party/`、所有源码与发布清单

## 实际执行检查与结果

执行以下只读核验命令：

```powershell
git status --short
git diff -- README.md README.zh-CN.md
git diff -- LICENSE docs/ third_party/
```

核验结果（以实际执行输出为准）：

- `LICENSE`、`docs/`、`third_party/` 均无改动。
- `NO-ANTHROPIC.md` 位于仓库根目录，且 `README.md`、`README.zh-CN.md` 中指向 `NO-ANTHROPIC.md` 与 `LICENSE` 的相对链接均可解析。
- 徽章使用与现有 README 一致的 `style=flat-square` 格式，且明确区分了 `Anthropic models`（不欢迎）与 harness 工具（欢迎）。
- `NO-ANTHROPIC.md`、`README.md`、`README.zh-CN.md` 均未引入与 MIT 授权冲突的限制性法律条款。
