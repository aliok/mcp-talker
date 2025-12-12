# MCP Talker

A generic Golang implementation of an MCP (Model Context Protocol) client that connects to MCP servers and uses any OpenAI-compatible LLM API to interact with exposed tools via chat.

## Features

- Connects to MCP servers via Streamable HTTP
- Works with any OpenAI-compatible API (OpenAI, Anthropic, Google Gemini, etc.)
- Logs all HTTP traffic (requests and responses) for debugging
- **Advanced schema cleaning for strict LLM validators (especially Gemini)**:
  - Sanitizes tool names (removes problematic characters, converts `mcp__foo__bar-baz` to `foo_bar_baz`)
  - Removes emojis and non-ASCII characters from descriptions
  - Strips markdown formatting from descriptions
  - Ensures `additionalProperties: false` for object schemas
  - Adds missing `properties` fields for strict validation
- Implements an agent loop with automatic tool calling
- Interactive chat interface with full tool calling support
- Fully configurable via command-line flags

## Prerequisites

- Go 1.21 or later
- A running MCP server (e.g., http://localhost:8090/mcp)
- API key for your chosen LLM provider (OpenAI, Anthropic, Google, etc.)

## Installation

1. Clone the repository or navigate to the project directory:
```bash
cd mcp-talker
```

2. Install dependencies:
```bash
go mod download
```

3. Set up your environment variable:
```bash
export LLM_API_KEY="your-api-key-here"
```

## Usage

The application requires the following command-line flags:

- `-api-base-url`: The base URL for the OpenAI-compatible API (required)
- `-model`: The model identifier to use (required)
- `-mcp-url`: The URL of your MCP server (default: "http://localhost:8090/mcp")
- `-max-turns`: Maximum number of conversation turns (default: 5)
- `-system-prompt`: Custom system prompt for the assistant (default: "You are a helpful assistant with access to tools.")

### Examples

#### Using OpenAI:
```bash
export LLM_API_KEY=sk-...
go run main.go \
  -api-base-url https://api.openai.com/v1 \
  -model gpt-4
```

#### Using Google Gemini:
```bash
export LLM_API_KEY=your-gemini-api-key
go run main.go \
  -api-base-url https://generativelanguage.googleapis.com/v1beta/openai \
  -model gemini-2.5-flash
```

#### Using Anthropic (if OpenAI-compatible endpoint available):
```bash
export LLM_API_KEY=sk-ant-...
go run main.go \
  -api-base-url https://api.anthropic.com/v1 \
  -model claude-3-5-sonnet-20241022
```

#### With Custom Configuration:
```bash
export LLM_API_KEY=your-api-key
go run main.go \
  -api-base-url https://api.openai.com/v1 \
  -model gpt-4 \
  -mcp-url http://localhost:9000/mcp \
  -max-turns 10 \
  -system-prompt "You are a helpful coding assistant."
```

### Building

Build the application:
```bash
go build -o mcp-talker
```

Then run:
```bash
./mcp-talker -api-base-url https://api.openai.com/v1 -model gpt-4
```

### Interactive Usage

Once running, you can chat with the assistant. It will automatically use the tools available from the MCP server when needed.

Type `quit` or `exit` to exit the application.

## Configuration Flags

| Flag             | Description                                      | Required | Default                                             |
|------------------|--------------------------------------------------|----------|-----------------------------------------------------|
| `-api-base-url`  | OpenAI-compatible API base URL                   | Yes      | None                                                |
| `-model`         | Model identifier (e.g., gpt-4, gemini-2.5-flash) | Yes      | None                                                |
| `-mcp-url`       | MCP server URL                                   | No       | `http://localhost:8090/mcp`                         |
| `-max-turns`     | Maximum conversation turns per user input        | No       | `5`                                                 |
| `-system-prompt` | System prompt for the assistant                  | No       | `You are a helpful assistant with access to tools.` |

## Architecture

The application consists of:

1. **LoggingRoundTripper**: HTTP middleware that logs all requests and responses for debugging
2. **sanitizeToolName()**: Converts MCP tool names to LLM-compatible format (e.g., `mcp__flights__get_api-airports-search` → `flights_get_api_airports_search`)
3. **cleanToolDescription()**: Removes emojis, non-ASCII characters, and markdown formatting from tool descriptions
4. **cleanSchema()**: Recursively cleans JSON schemas to ensure compatibility with strict LLM validators:
   - Removes problematic fields (`title`, `examples`, `default`, `$schema`)
   - Ensures all objects have `type: "object"` and `additionalProperties: false`
   - Ensures all objects have a `properties` field (even if empty)
   - Cleans descriptions within schema properties
5. **main()**: Orchestrates the MCP client connection, tool listing, and interactive chat loop

The chat loop implements an agent pattern where:
1. User provides input
2. LLM processes the input and decides which tools to call (if any)
3. Tool names are mapped from sanitized names back to original MCP names
4. Tools are executed via the MCP server
5. Results are fed back to the LLM
6. LLM provides a final answer or makes additional tool calls
7. Steps 2-6 repeat up to `max-turns` times until a final answer is provided

## API Compatibility

This tool works with any API that implements the OpenAI Chat Completions API format. Known compatible providers:

- **OpenAI**: `https://api.openai.com/v1`
- **Google Gemini**: `https://generativelanguage.googleapis.com/v1beta/openai`
- **Azure OpenAI**: `https://<resource>.openai.azure.com/openai/deployments/<deployment>`
- Other OpenAI-compatible endpoints

Note: Some providers may have different authentication mechanisms or slight API variations. This tool uses the standard OpenAI SDK authentication via API key.

## Dependencies

- [mcp-go](https://github.com/mark3labs/mcp-go) - MCP Go SDK for Model Context Protocol
- [go-openai](https://github.com/sashabaranov/go-openai) - OpenAI API client for Go (compatible with OpenAI-compatible APIs)

## Troubleshooting

### No tools available
Ensure your MCP server is running and accessible at the URL specified by `-mcp-url`.

### API errors
- Verify your `LLM_API_KEY` environment variable is set correctly
- Check that the `-api-base-url` is correct for your provider
- Ensure the `-model` identifier is valid for your provider

### "MALFORMED_FUNCTION_CALL" errors (Gemini)
If you see errors like `finish_reason: "function_call_filter: MALFORMED_FUNCTION_CALL"` when using Gemini:
- This is typically caused by strict schema validation requirements
- The tool automatically sanitizes tool names and cleans schemas for Gemini compatibility
- If you still encounter issues, the tool names or schemas may contain characters that the validator rejects
- Check the logs to see what was sent to the API

### Schema errors
Some LLMs are stricter about JSON schema format. This tool includes extensive schema cleaning specifically designed for strict validators like Gemini:
- Tool names are sanitized to remove problematic characters
- Descriptions are cleaned of emojis and markdown
- Object schemas include required `additionalProperties` and `properties` fields

If you encounter schema-related errors with other LLM providers, you may need to adjust the `cleanSchema()` or `sanitizeToolName()` functions for provider-specific requirements.

## License

MIT
