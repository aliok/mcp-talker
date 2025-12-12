# AI Agents and MCP Talker

## Overview

This tool enables AI agents to interact with MCP (Model Context Protocol) servers through any OpenAI-compatible API. It acts as a bridge between LLM providers and MCP tool servers, handling all the complexity of schema translation and tool calling.

## How It Works with AI Agents

### Architecture

```
User Input → MCP Talker → LLM (OpenAI/Gemini/Anthropic/etc.)
                ↓              ↓
            MCP Server ← Tool Calls
                ↓
            Tool Results → Back to LLM → Final Answer
```

### The Problem This Solves

MCP servers expose tools with schemas that may not be compatible with all LLM providers. Different LLMs have different requirements:

- **Gemini**: Very strict schema validation, rejects certain tool name patterns, markdown in descriptions, missing `additionalProperties` fields
- **OpenAI**: More lenient but still has specific requirements
- **Anthropic**: Different API format (though this tool uses OpenAI-compatible endpoints)

This tool automatically translates MCP schemas into formats that work with strict validators.

## Schema Translation Features

### Tool Name Sanitization

MCP tool names like:
- `mcp__flights__get_api-airports-search`
- `mcp__weather__get-forecast`
- `database__query__execute_v2`

Are sanitized to:
- `flights_get_api_airports_search`
- `weather_get_forecast`
- `database_query_execute_v2`

This ensures compatibility with LLMs that reject mixed separators (double underscores, hyphens, etc.).

### Description Cleaning

Descriptions are cleaned to remove:
- **Emojis and non-ASCII characters**: `⚠️`, `→`, etc.
- **Markdown formatting**: `**bold**`, `*italic*`, backticks
- **Multiple spaces**: Collapsed to single spaces

Example:
```
Before: "⚠️ **Important:** Use this to search flights → returns JSON"
After:  "Important: Use this to search flights returns JSON"
```

### Schema Normalization

All object schemas are normalized to include:
- `type: "object"` explicitly set
- `additionalProperties: false` for strict validation
- `properties: {}` field (even if empty)

This satisfies strict validators like Gemini that require these fields.

## Using with Different AI Providers

### Google Gemini
Gemini is the most strict validator. This tool was specifically enhanced to work with Gemini's requirements:
```bash
export LLM_API_KEY=your-gemini-key
./mcp-talker \
  -api-base-url https://generativelanguage.googleapis.com/v1beta/openai \
  -model gemini-2.5-flash
```

### OpenAI
Works out of the box:
```bash
export LLM_API_KEY=sk-...
./mcp-talker \
  -api-base-url https://api.openai.com/v1 \
  -model gpt-4
```

### Other Providers
Any OpenAI-compatible API should work. The schema cleaning is generic enough to work with most providers.

## Use Cases

### 1. Development and Testing
Test your MCP tools with different LLMs to ensure compatibility:
```bash
# Test with Gemini
./mcp-talker -api-base-url https://generativelanguage.googleapis.com/v1beta/openai -model gemini-2.5-flash

# Test with OpenAI
./mcp-talker -api-base-url https://api.openai.com/v1 -model gpt-4
```

### 2. Production Agent Systems
Use as a component in larger agent systems where you need:
- MCP tool access
- Multi-provider LLM support
- Automatic schema translation

### 3. Debugging
The built-in request/response logging helps debug:
- Schema validation issues
- Tool calling problems
- API compatibility issues

## Development with AI Assistance

This project was developed with assistance from Claude (Anthropic's AI assistant). The key challenges solved were:

### Initial Problem
Google Gemini was rejecting MCP tool schemas with:
```
finish_reason: "function_call_filter: MALFORMED_FUNCTION_CALL"
```

### Root Causes Identified
1. **Tool names**: Mixed separators (`__`, `-`) were rejected
2. **Descriptions**: Emojis and markdown confused the validator
3. **Schema structure**: Missing `additionalProperties` and `properties` fields

### Solutions Implemented
1. **`sanitizeToolName()`**: Normalizes tool names to simple underscore-separated format
2. **`cleanToolDescription()`**: Removes problematic characters from descriptions
3. **`cleanSchema()`**: Recursively ensures schema compliance
4. **Bidirectional mapping**: Maps sanitized names back to original MCP names

### Development Process
- Started with basic MCP client implementation
- Encountered Gemini validation errors
- Iteratively identified and fixed compatibility issues
- Added generic solutions that work across providers
- Documented findings for future developers

## Contributing

If you encounter compatibility issues with other LLM providers:

1. Check the error message for schema validation issues
2. Add provider-specific handling in `cleanSchema()` or `sanitizeToolName()`
3. Document the requirements in this file
4. Submit a pull request with your fixes

## Credits

- **Development**: Ali Ok
- **AI Assistance**: Claude (Anthropic) - schema cleaning logic, Gemini compatibility fixes, documentation
- **Libraries**:
  - [mcp-go](https://github.com/mark3labs/mcp-go) - MCP SDK
  - [go-openai](https://github.com/sashabaranov/go-openai) - OpenAI-compatible API client

## Further Reading

- [Model Context Protocol Specification](https://spec.modelcontextprotocol.io/)
- [OpenAI Function Calling](https://platform.openai.com/docs/guides/function-calling)
- [Gemini Function Calling](https://ai.google.dev/gemini-api/docs/function-calling)
