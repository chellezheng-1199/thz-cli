---
name: thz-cli
last_updated: 2026-06-01
---

# thz-cli Strategy

## Target problem

开发者在终端里需要一套统一、有辨识度的 AI 助手入口，但现有工具要么太重、要么品牌感弱，难以形成「一敲命令就进入工作状态」的仪式感。

## Our approach

做一个轻量 Go CLI：输入 `thz` 即呈现类似 Claude Code 的启动画面与交互壳，先保证视觉与交互体验到位，再逐步接入真实能力（模型、插件、会话）。

## Who it's for

**Primary:** 终端重度用户 — 他们用 `thz` 作为日常 AI 工作入口，期望秒开、界面熟悉、可扩展。

## Key metrics

- **日活启动次数** — 本地或遥测统计 `thz` 被调用的次数
- **首屏停留时间** — 从启动到首次输入的间隔，衡量仪式感是否妨碍效率
- **会话完成率** — 进入交互后完成至少一轮对话的比例

## Tracks

### 启动体验（Splash & TUI）

打造 Claude 风格的 ASCII 品牌、配色与欢迎信息，支持无参数启动即进入交互。

_Why it serves the approach:_ 这是产品第一印象，决定用户是否愿意把 `thz` 设为默认入口。

### 命令与安装

`go install` / 二进制分发、`thz` 全局可用、基础子命令（help、version）。

_Why it serves the approach:_ 降低使用门槛，让「敲 thz」成为肌肉记忆。

## Not working on

- 云端账号体系与计费（首期不做）
- 完整 MCP/插件生态（首期仅 demo 壳）

## Marketing

**One-liner:** 在终端敲 `thz`，像 Claude 一样进入你的 AI 工作台。

**Key message:** 轻量、熟悉、可扩展 — 先好看好用，再接大脑。
