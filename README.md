# MiniCoder

MiniCoder is a Go-based local coding agent. It runs in your terminal, reads your project, calls workspace tools, executes verification commands, edits files safely, and keeps enough conversation state to continue longer tasks.

The project uses CloudWeGo Eino for model integration and the existing `OPENAI_*` configuration convention for OpenAI-compatible providers.

## Features

- Streaming terminal responses.
- Multi-round tool calling loop.
- Parallel tool execution when the model requests multiple tools at once.
- Context compression with model-generated summaries and deterministic fallback.
- Session save, list, and resume.
- Changed-file tracking with `/diff`.
- Workspace tools:
  - `bash` for shell commands with timeout and dangerous-command blocking.
  - `read_file` for numbered file reads.
  - `write_file` for file creation or complete overwrite.
  - `edit_file` for exact unique string replacement with diff output.
  - `glob` for file discovery.
  - `grep` for regex search.
  - `agent` for isolated sub-task delegation.

## Configuration

MiniCoder reads configuration through the project config loader. Put these values in `backend/.env`:

```env
OPENAI_API_KEY=<your-api-key>
OPENAI_BASE_URL=https://api.openai.com/v1
OPENAI_MODEL=gpt-4.1-mini

MINICODER_MAX_TOKENS=4096
MINICODER_TEMPERATURE=0
MINICODER_MAX_CONTEXT=128000
MINICODER_MAX_ROUNDS=50
```

`OPENAI_BASE_URL` can point to any OpenAI-compatible provider.

## Usage

Run from the backend module:

```bash
cd backend
go run . chat
```

Run a one-shot prompt:

```bash
go run . chat -p "Summarize this project structure"
```

Resume a saved session:

```bash
go run . chat -r <session-id>
```

Override the model for one process:

```bash
go run . chat -m gpt-4.1-mini
```

## REPL Commands

- `/help` shows available commands.
- `/reset` clears conversation history.
- `/model` shows the current model.
- `/model <name>` switches model and resets conversation.
- `/tokens` shows token usage and estimated cost when known.
- `/compact` compresses conversation context.
- `/diff` lists files modified in the current session.
- `/save` saves the current session.
- `/sessions` lists saved sessions.
- `/tools` lists available tools.
- `/exit` exits the REPL.

## Safety Model

- File paths are resolved inside the current workspace.
- `edit_file` only edits UTF-8 text files and requires `old_string` to appear exactly once.
- Shell commands run in the workspace and block common destructive patterns.
- Tool outputs are truncated before entering conversation history.
- `.env` files are ignored by git.

## Development

Run tests:

```bash
cd backend
go test ./...
```

Format Go code:

```bash
gofmt -w .
```
