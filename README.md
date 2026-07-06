# MiniCoder

MiniCoder 是一个使用 Go 编写的本地编码助手学习项目。它运行在终端里，通过 CloudWeGo Eino 接入 OpenAI 兼容模型，并让模型在当前工作区内读取文件、搜索代码、执行验证命令、编辑文件和管理较长对话上下文。

这个项目的目标不是做一个生产级通用平台，而是把「本地 Agent 如何工作」拆开学习清楚：模型如何流式输出、工具调用如何循环、上下文如何压缩、文件修改如何受控、CLI 如何给用户及时反馈。

## 功能概览

- 终端流式输出。
- 多轮模型与工具调用循环。
- 同一轮多个工具调用可并发执行。
- 上下文自动压缩：先裁剪工具输出，再总结旧消息，必要时硬压缩。
- 会话保存、列表和恢复。
- 当前会话文件变更追踪，支持 `/diff` 查看。
- 工作区安全边界，文件工具不能默认越过当前 workspace。
- 可用工具：
  - `bash`：在工作区内执行 shell 命令，带超时和危险命令拦截。
  - `read_file`：读取文本文件并返回行号。
  - `write_file`：新建文件或完整覆盖文件。
  - `edit_file`：通过唯一 `old_string` 精确替换文本，并返回 diff。
  - `glob`：按 glob 模式发现文件。
  - `grep`：按正则搜索文本。
  - `agent`：为复杂子任务启动隔离上下文的子 agent。

## 配置

MiniCoder 通过项目配置加载器读取环境变量。可以把配置放到 `backend/.env`：

```env
OPENAI_API_KEY=<your-api-key>
OPENAI_BASE_URL=https://api.openai.com/v1
OPENAI_MODEL=gpt-4.1-mini

MINICODER_MAX_TOKENS=4096
MINICODER_TEMPERATURE=0
MINICODER_MAX_CONTEXT=128000
MINICODER_MAX_ROUNDS=50
```

说明：

- `OPENAI_API_KEY`、`OPENAI_BASE_URL`、`OPENAI_MODEL` 用于配置 OpenAI 兼容模型服务。
- `MINICODER_MAX_TOKENS` 控制单次模型输出预算。
- `MINICODER_TEMPERATURE` 控制模型随机性。
- `MINICODER_MAX_CONTEXT` 控制上下文压缩预算。
- `MINICODER_MAX_ROUNDS` 控制一次用户请求最多允许多少轮工具调用。

## 使用方式

进入 Go 模块目录：

```bash
cd backend
```

启动交互式聊天：

```bash
go run . chat
```

执行一次性请求：

```bash
go run . chat -p "总结一下这个项目的目录结构"
```

恢复会话：

```bash
go run . chat -r <session-id>
```

临时指定模型：

```bash
go run . chat -m gpt-4.1-mini
```

## REPL 命令

- `/help`：查看可用命令。
- `/reset`：清空当前对话历史。
- `/model`：查看当前模型。
- `/model <name>`：切换模型并重置对话。
- `/tokens`：查看 token 用量；模型价格表已知时会估算费用。
- `/compact`：手动压缩上下文。
- `/diff`：查看当前会话修改过的文件。
- `/save`：保存当前会话。
- `/sessions`：列出已保存会话。
- `/tools`：列出当前可用工具。
- `/exit`：退出 REPL。

## 完整运行流程

下面的流程图展示了从用户发送消息到客户端输出结果的完整链路，包括 CLI 输入、配置加载、模型流式输出、工具执行、上下文压缩和会话状态更新。

```mermaid
flowchart TD
    U["用户在终端输入消息"] --> CLI["Cobra chat 命令"]
    CLI --> MODE{"运行模式"}
    MODE -->|"chat"| REPL["交互式 REPL"]
    MODE -->|"-p prompt"| ONESHOT["一次性请求"]
    MODE -->|"-r session-id"| RESUME["读取历史会话"]

    REPL --> INPUT["读取用户输入"]
    ONESHOT --> INPUT
    RESUME --> LOAD["LoadSession: 从 ~/.minicoder/sessions 读取消息和模型"]
    LOAD --> INPUT

    INPUT --> CFG["加载配置"]
    CFG --> OPENAI["OPENAI_API_KEY / OPENAI_BASE_URL / OPENAI_MODEL"]
    CFG --> RUNTIME["MINICODER_MAX_TOKENS / TEMPERATURE / MAX_CONTEXT / MAX_ROUNDS"]
    OPENAI --> VALIDATE["校验必要配置"]
    RUNTIME --> VALIDATE

    VALIDATE --> MODEL["NewEinoChatModel: 创建 Eino OpenAI 兼容模型"]
    VALIDATE --> WORKSPACE["NewWorkspace: 解析并固定工作区根目录"]
    WORKSPACE --> TOOLSET["构造工具集"]
    TOOLSET --> BASH["bash"]
    TOOLSET --> READ["read_file"]
    TOOLSET --> WRITE["write_file"]
    TOOLSET --> EDIT["edit_file"]
    TOOLSET --> GLOB["glob"]
    TOOLSET --> GREP["grep"]
    TOOLSET --> SUBAGENT["agent"]
    MODEL --> AGENT["NewDefault: 创建 MiniCoder Agent"]
    TOOLSET --> AGENT

    AGENT --> APPEND_USER["追加 UserMessage 到会话历史"]
    APPEND_USER --> PRE_COMPRESS["MaybeCompress: 请求前上下文检查"]
    PRE_COMPRESS --> SNIP1{"超过 50% 上下文预算?"}
    SNIP1 -->|"是"| SNIP_TOOL["裁剪过长 ToolMessage，保留头尾"]
    SNIP1 -->|"否"| SUMMARY1
    SNIP_TOOL --> SUMMARY1{"超过 70% 且历史足够长?"}
    SUMMARY1 -->|"是"| MODEL_SUMMARY["调用模型总结旧消息"]
    MODEL_SUMMARY --> SUMMARY_FALLBACK{"总结成功?"}
    SUMMARY_FALLBACK -->|"否"| EXTRACT_SUMMARY["确定性兜底摘要：文件路径和错误线索"]
    SUMMARY_FALLBACK -->|"是"| KEEP_RECENT["保留最近消息窗口"]
    EXTRACT_SUMMARY --> KEEP_RECENT
    SUMMARY1 -->|"否"| COLLAPSE1
    KEEP_RECENT --> COLLAPSE1{"超过 90% 上下文预算?"}
    COLLAPSE1 -->|"是"| HARD_COMPRESS["硬压缩：保留更小最近窗口"]
    COLLAPSE1 -->|"否"| ROUND
    HARD_COMPRESS --> ROUND["进入模型-工具循环"]

    ROUND --> ROUND_LIMIT{"是否超过 MAX_ROUNDS?"}
    ROUND_LIMIT -->|"是"| MAX_ERR["返回最大轮数错误"]
    ROUND_LIMIT -->|"否"| FULL_MESSAGES["拼接 SystemPrompt + 历史消息"]
    FULL_MESSAGES --> STREAM["model.Stream: 调用 Eino 流式接口"]
    STREAM --> TOKEN["onToken: 文本 chunk 立即输出到终端"]
    STREAM --> CONCAT["ConcatMessages: 合并流式 chunk"]
    CONCAT --> ASSISTANT["追加 AssistantMessage"]

    ASSISTANT --> HAS_TOOL{"AssistantMessage 是否包含 tool_calls?"}
    HAS_TOOL -->|"否"| FINAL["得到最终回答"]
    FINAL --> CLIENT_OUT["客户端完成输出"]

    HAS_TOOL -->|"是"| TOOL_NOTIFY["onTool: CLI 展示即将调用的工具"]
    TOOL_NOTIFY --> PARALLEL["executeToolCalls: 并发执行同一轮工具"]

    PARALLEL --> TOOL_ROUTE{"按工具名分发"}
    TOOL_ROUTE --> BASH_RUN["bash: 超时控制 + 危险命令拦截 + 输出截断"]
    TOOL_ROUTE --> READ_RUN["read_file: workspace 内读取 + 行号 + 行数限制"]
    TOOL_ROUTE --> WRITE_RUN["write_file: workspace 内写入 + 记录 changed files"]
    TOOL_ROUTE --> EDIT_RUN["edit_file: UTF-8 校验 + old_string 唯一匹配 + diff"]
    TOOL_ROUTE --> GLOB_RUN["glob: 跳过生成目录 + 限制结果数量"]
    TOOL_ROUTE --> GREP_RUN["grep: 正则搜索 + 限制命中数量"]
    TOOL_ROUTE --> AGENT_RUN["agent: 创建子 agent，过滤 agent 工具防止递归"]

    BASH_RUN --> TOOL_RESULT["收集工具结果"]
    READ_RUN --> TOOL_RESULT
    WRITE_RUN --> TOOL_RESULT
    EDIT_RUN --> TOOL_RESULT
    GLOB_RUN --> TOOL_RESULT
    GREP_RUN --> TOOL_RESULT
    AGENT_RUN --> TOOL_RESULT

    PARALLEL --> INTERRUPT{"用户中断或 ctx 取消?"}
    INTERRUPT -->|"是"| BACKFILL["用 [interrupted] 补齐未完成 tool_call"]
    BACKFILL --> CANCEL_ERR["返回取消错误"]
    INTERRUPT -->|"否"| TOOL_RESULT

    TOOL_RESULT --> TRIM["TrimToolOutput: 工具输出进入历史前截断"]
    TRIM --> APPEND_TOOL["追加 ToolMessage，并绑定 tool_call_id"]
    APPEND_TOOL --> POST_COMPRESS["MaybeCompress: 工具结果后再次压缩上下文"]
    POST_COMPRESS --> ROUND

    CLIENT_OUT --> SAVE_OPTION{"用户执行 /save?"}
    SAVE_OPTION -->|"是"| SAVE["SaveSession: 保存到 ~/.minicoder/sessions"]
    SAVE_OPTION -->|"否"| END["等待下一次输入或退出"]
    SAVE --> END

    END --> DIFF_OPTION{"用户执行 /diff?"}
    DIFF_OPTION -->|"是"| CHANGED["ChangeTracker.List: 展示本会话修改文件"]
    DIFF_OPTION -->|"否"| NEXT["继续 REPL 或结束进程"]
    CHANGED --> NEXT
```

## 关键设计

### 1. Agent 循环

每次用户输入都会先进入消息历史，再由模型生成响应。如果模型返回普通文本，客户端直接输出最终结果；如果模型返回工具调用，MiniCoder 会执行工具，把工具结果写回消息历史，然后继续下一轮模型调用。这个循环最多执行 `MINICODER_MAX_ROUNDS` 轮，避免模型陷入无限工具调用。

### 2. 流式输出

模型调用使用 Eino 的流式接口。每收到一个文本 chunk，CLI 会立即通过 `onToken` 输出给用户；同时，MiniCoder 会把所有 chunk 合并成完整的 `AssistantMessage`，用于后续工具调用判断和会话恢复。

### 3. 工具执行

工具参数由模型以 JSON 形式传入，MiniCoder 根据工具名分发执行。同一轮中如果模型请求多个工具，工具会并发执行；每个工具结果都会被截断后写入 `ToolMessage`，避免大输出撑爆上下文。

写入类工具会记录变更文件：

- `write_file` 写入成功后记录文件。
- `edit_file` 替换成功后记录文件，并返回简化 diff。
- `/diff` 使用这份记录展示当前会话修改过哪些文件。

### 4. 上下文压缩

MiniCoder 用三层策略控制上下文长度：

1. 超过 50% 预算：裁剪过长的工具输出，只保留头尾。
2. 超过 70% 预算：总结较早消息，并保留最近消息窗口。
3. 超过 90% 预算：执行更激进的硬压缩，保留更小的最近消息窗口。

总结优先调用模型完成；如果模型不可用或总结失败，会退化为确定性摘要，保留历史中出现过的文件路径和错误信息。

### 5. 安全边界

- 所有文件路径都会经过 workspace 解析，默认不能访问工作区外的文件。
- `edit_file` 只处理 UTF-8 文本文件，并要求 `old_string` 出现且只出现一次。
- `bash` 会拦截常见高风险命令，例如强制递归删除、格式化磁盘、管道下载脚本直接执行等。
- 所有工具输出都会限制长度。

## 开发

运行测试：

```bash
cd backend
go test ./...
```

格式化 Go 代码：

```bash
gofmt -w .
```
