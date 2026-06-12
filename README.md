# thz-cli

太赫兹（THz）PDF 知识库终端工具：`thz` 提供 Claude 风格 TUI 交互，`thz-server` 提供内网 RAG 共享服务（混合检索 + 带页码引用的流式问答）。

## 功能概览


| 组件           | 职责                                |
| ------------ | --------------------------------- |
| `thz`        | 终端 REPL：流式问答、引用分组展示、打开 PDF        |
| `thz-server` | HTTP 服务：索引构建、混合检索、LLM 流式生成、引用校验   |
| 索引           | 增量更新，直接写入 `data/index/`           |
| 检索           | BM25（含 CJK bigram）+ 向量余弦 + RRF 融合 |
| 解析           | PDF → markitdown → markdown → 索引  |


## 架构

```
研究人员 ── thz CLI ──HTTP──► thz-server
                                ├─ ingest → PDF → markitdown → markdown → 索引
                                ├─ query  → 混合检索 → LLM 流式生成 → claim 校验
                                └─ SSE 流式推送（状态 + answer delta + 引用）
语料管理员 ── 共享 PDF 目录 + POST /ingest
```

详细设计文档：

- [docs/README.md](./docs/README.md) — 文档索引与实现差异说明
- [docs/solutions/architecture-patterns/thz-pdf-rag-shared-service.md](./docs/solutions/architecture-patterns/thz-pdf-rag-shared-service.md) — 架构模式（现行）
- [docs/brainstorms/2026-06-02-thz-rag-bleve-requirements.md](./docs/brainstorms/2026-06-02-thz-rag-bleve-requirements.md) — 需求 R1–R17
- [docs/plans/2026-06-02-001-feat-thz-rag-bleve-service-plan.md](./docs/plans/2026-06-02-001-feat-thz-rag-bleve-service-plan.md) — 实现计划（已完成）

## 环境要求

- **Go** 1.25+
- **Python 3.10+** + `markitdown[pdf]`（PDF 文本提取，需 Python 3.10+）
- **Ollama**（可选）：重新 ingest 时需要 embedding，默认模型 `nomic-embed-text`
- **LLM API**：OpenAI 兼容接口（如 DeepSeek），用于 `/ask` 流式生成答案

### 安装 Python 依赖

```bash
# 确保使用 Python 3.10+
python3.11 -m pip install 'markitdown[pdf]'
```

## 快速开始

仓库已包含 **6 篇 THz 论文 PDF** 及 **预构建索引**（`data/index/`，722 chunks）。可直接体验问答。

### 1. 配置

复制并编辑根目录 `config.yaml`（或通过环境变量 `THZ_CONFIG` 指定配置文件路径）：

```yaml
server:
  addr: ":8080"
  index_root: "./data/index"      # 索引目录
  pdf_root: "./pdfs"              # PDF 语料目录
  ingest_report: "./data/ingest-report.jsonl"

embedding:
  ollama_url: "http://127.0.0.1:11434"
  model: "nomic-embed-text"

llm:
  api_url: "https://api.deepseek.com/v1"   # 替换为你的 LLM 端点
  api_key: ""                               # 建议留空，用环境变量或本地密钥文件注入
  model: "deepseek-chat"

client:
  api_url: "http://127.0.0.1:8080"
  pdf_root: "./pdfs"
```

> **安全提示**：请勿将真实 API Key 提交到 Git。生产环境通过私有 `config.yaml` 或密钥管理注入 `llm.api_key`。

配置文件查找顺序（`config.Load`）：

1. 环境变量 `THZ_CONFIG` 指定的路径
2. 当前目录 `./config.yaml`
3. `~/.thz/config.yaml`

### 2. 启动服务

```bash
go run ./cmd/thz-server
# 或
go install ./cmd/thz-server && thz-server
```

验证：

```bash
curl http://127.0.0.1:8080/health
curl http://127.0.0.1:8080/status
```

### 3. 启动 CLI

另开终端：

```bash
go run ./cmd/thz
# 或
go install ./cmd/thz && thz
```

在提示符 `›` 后直接输入问题，例如：

```
› 太赫兹时域光谱的原理是什么？
```

流式输出效果：

```
  检索中…
  生成中…
  答案
  太赫兹时域光谱（THz-TDS）是一种利用超短激光脉冲产生和探测太赫兹波的技术...

  引用
  基于太赫兹特征波谱的有机分子检测与分析研究_闫慧
    1. [p.7] 太赫兹光谱技术包括太赫兹时域光谱（THz-TDS）和太赫兹频域光谱...
    2. [p.13] THz-TDS 系统由飞秒激光器、太赫兹辐射器和探测器组成...
```

### 4.（可选）重新构建索引

语料变更或需要全量重建时，在 CLI 中直接输入：

```
› ingest
```

CLI 会触发 ingest 并实时显示进度条：

```
  开始构建索引…
  ⠋ 解析 [████████████████░░░░] 5/6 慢性病智能医疗问答系统构建与评价...
  ⠙ 嵌入 [████████████████░░░░] 5/6 慢性病智能医疗问答系统构建与评价...
✓ 完成: 6 处理, 0 跳过, 0 失败, 722 chunks
```

也可通过 HTTP API 触发：

```bash
curl -X POST http://127.0.0.1:8080/ingest
# 实时进度（SSE）
curl http://127.0.0.1:8080/ingest/progress
```

ingest 流程：

1. 扫描 `pdfs/` 目录
2. 用 markitdown 提取 PDF 文本，保存为 `data/markitdown/*.md`
3. 分块（chunk）并生成向量嵌入
4. 增量写入 `data/index/`

## CLI 命令


| 输入                    | 说明                                    |
| --------------------- | ------------------------------------- |
| 直接输入问题                | 调用 RAG，流式展示答案 + 引用（按文档分组）             |
| `cite N`              | 打开第 N 条引用 PDF（需 `client.pdf_root` 正确） |
| `cite cite-N`         | 按 citation ID 打开                      |
| `ingest`              | 触发索引构建并实时显示进度                         |
| `help` / `?`          | 显示帮助                                  |
| `clear` / `cls`       | 清屏并重新显示启动画面                           |
| `version`             | 版本信息                                  |
| `exit` / `quit` / `q` | 退出                                    |
| Ctrl+C                | 空行时退出；有输入时取消当前行                       |
| `--splash`            | 仅显示启动画面（flag，非 REPL 命令）               |


## HTTP API


| 方法   | 路径                 | 说明                                         |
| ---- | ------------------ | ------------------------------------------ |
| GET  | `/health`          | 健康检查                                       |
| GET  | `/status`          | 语料边界、ingest 状态、索引版本                        |
| POST | `/ask`             | `{"query":"..."}` → answer 或 refusal       |
| POST | `/ask/stream`      | SSE 流式问答，推送 `status` / `delta` / `done` 事件 |
| POST | `/ingest`          | 触发增量 ingest（409 若进行中）                      |
| GET  | `/ingest/progress` | SSE 实时进度（触发 ingest + 推送事件）                 |


### 流式问答 SSE 事件

`POST /ask/stream` 返回 SSE 流，事件类型：


| 事件类型     | 数据格式                        | 说明                        |
| -------- | --------------------------- | ------------------------- |
| `status` | `retrieving` / `generating` | 当前阶段                      |
| `delta`  | 纯文本                         | answer 字段增量（已提取，非原始 JSON） |
| `done`   | `AskResponse` JSON          | 完整响应（含 citations/claims）  |
| `error`  | 错误信息字符串                     | 生成失败                      |


请求/响应类型见 `[internal/api/types.go](./internal/api/types.go)`。

**示例：**

```bash
curl -X POST http://127.0.0.1:8080/ask \
  -H 'Content-Type: application/json' \
  -d '{"query":"太赫兹时域光谱 TDS 原理"}'
```

成功返回 `type: "answer"`；LLM 不可用返回 HTTP 502。

## 项目结构

```
601-cli/
├── cmd/
│   ├── thz/              # CLI 入口（flag、REPL 启动）
│   └── thz-server/       # HTTP 服务入口
├── internal/
│   ├── api/              # HTTP JSON 契约（AskResponse、Citation 等）
│   ├── client/           # CLI 侧 HTTP 客户端（SSE 流式读取）
│   ├── config/           # YAML 配置加载与默认值
│   ├── embed/            # Ollama embedding 客户端
│   ├── generate/         # LLM 流式调用、prompt 构造、answer 提取
│   ├── index/            # Chunk 存储、BM25+向量检索
│   ├── ingest/           # PDF 扫描、markitdown 解析、增量 ingest
│   ├── normalize/        # THz 领域 query 扩展（同义词、单位换算）
│   ├── query/            # RAG 编排：检索 → 流式生成 → 校验
│   ├── server/           # HTTP 路由与 handler（SSE 推送）
│   └── ui/               # 终端 UI：启动画面、流式渲染、引用分组
├── pdfs/                 # PDF 语料（6 篇示例论文）
├── data/
│   ├── index/            # 索引（chunks.jsonl + manifest.json）
│   └── markitdown/       # markitdown 生成的 markdown 文件
├── config.example.yaml   # 示例配置（复制为 config.yaml 后使用）
└── STRATEGY.md           # 产品策略
```

## 生产部署（内网共享）

### 语料目录

团队共享存储挂载到服务主机，例如 `/data/thz-pdfs/`。研究员本机 `config.yaml` 中 `client.pdf_root` 指向相同挂载路径，以便 `cite` 打开 PDF。

### 服务配置要点


| 配置项        | YAML 路径                                     | 说明            |
| ---------- | ------------------------------------------- | ------------- |
| 监听地址       | `server.addr`                               | 默认 `:8080`    |
| 索引目录       | `server.index_root`                         | 索引目录          |
| PDF 根目录    | `server.pdf_root`                           | ingest 扫描来源   |
| 入库报告       | `server.ingest_report`                      | 失败文件 JSONL    |
| Ollama     | `embedding.ollama_url` / `embedding.model`  | 向量嵌入          |
| LLM        | `llm.api_url` / `llm.api_key` / `llm.model` | 答案生成（需支持流式）   |
| CLI 服务地址   | `client.api_url`                            | 指向 thz-server |
| CLI PDF 路径 | `client.pdf_root`                           | cite 打开本地 PDF |


## 策略与路线图

产品策略见 [STRATEGY.md](./STRATEGY.md)。当前实现将「先壳后大脑」中的大脑落地为 **内网 RAG 共享服务 + thz 客户端**。

## License

未指定 — 使用前请与仓库维护者确认。