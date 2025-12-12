// Package main implements an MCP (Model Context Protocol) client that connects to MCP servers
// and uses OpenAI-compatible LLM APIs to interact with exposed tools via chat.
//
// The application automatically cleans and sanitizes MCP tool schemas for compatibility
// with strict LLM validators (especially Google Gemini), handling issues like:
// - Problematic tool names with mixed separators (e.g., "mcp__foo__bar-baz")
// - Emojis and non-ASCII characters in descriptions
// - Markdown formatting in schema descriptions
// - Missing required schema fields for strict validation
//
// See README.md for usage examples and configuration options.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/sashabaranov/go-openai"
)

var (
	mcpServerURL string
	model        string
	maxTurns     int
	apiBaseURL   string
	systemPrompt string
)

// LoggingRoundTripper wraps http.RoundTripper to log requests and responses
type LoggingRoundTripper struct {
	wrapped http.RoundTripper
}

func (lrt *LoggingRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	// Log request
	fmt.Printf("\n>>> 🚀 SENDING REQUEST: %s %s\n", req.Method, req.URL)
	if req.Body != nil {
		bodyBytes, err := io.ReadAll(req.Body)
		if err == nil {
			req.Body = io.NopCloser(bytes.NewBuffer(bodyBytes))

			var prettyJSON bytes.Buffer
			if err := json.Indent(&prettyJSON, bodyBytes, "", "  "); err == nil {
				fmt.Println(prettyJSON.String())
			} else {
				fmt.Println(string(bodyBytes))
			}
		}
	}

	// Make the actual request
	resp, err := lrt.wrapped.RoundTrip(req)
	if err != nil {
		return resp, err
	}

	// Log response
	fmt.Printf("\n<<< 📥 RECEIVED RESPONSE: %d\n", resp.StatusCode)
	if resp.Body != nil {
		bodyBytes, err := io.ReadAll(resp.Body)
		if err == nil {
			resp.Body = io.NopCloser(bytes.NewBuffer(bodyBytes))

			var prettyJSON bytes.Buffer
			if err := json.Indent(&prettyJSON, bodyBytes, "", "  "); err == nil {
				fmt.Println(prettyJSON.String())
			} else {
				fmt.Println("<Response content not decodable or empty>")
			}
		}
	}

	return resp, nil
}

// sanitizeToolName cleans tool names for strict LLM validators like Gemini
// Converts names like "mcp__flights__get_api-airports-search" to "flights_airports_search"
func sanitizeToolName(name string) string {
	// Replace common separators with underscores
	sanitized := strings.ReplaceAll(name, "__", "_")
	sanitized = strings.ReplaceAll(sanitized, "-", "_")
	sanitized = strings.ReplaceAll(sanitized, ".", "_")

	// Remove common prefixes that look like namespaces
	sanitized = strings.TrimPrefix(sanitized, "mcp_")

	// Ensure it starts with a letter (some validators require this)
	if len(sanitized) > 0 && (sanitized[0] >= '0' && sanitized[0] <= '9') {
		sanitized = "tool_" + sanitized
	}

	// Remove any non-alphanumeric characters except underscores
	cleaned := strings.Builder{}
	for _, r := range sanitized {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			cleaned.WriteRune(r)
		}
	}

	return cleaned.String()
}

// cleanToolDescription cleans tool description text for LLM compatibility
func cleanToolDescription(desc string) string {
	// Remove emojis and other non-ASCII characters
	cleanedDesc := strings.Map(func(r rune) rune {
		if r > 127 {
			return -1 // Remove non-ASCII characters
		}
		return r
	}, desc)

	// Remove markdown formatting that might confuse strict parsers
	cleanedDesc = strings.ReplaceAll(cleanedDesc, "**", "")
	cleanedDesc = strings.ReplaceAll(cleanedDesc, "__", "")
	cleanedDesc = strings.ReplaceAll(cleanedDesc, "*", "")
	cleanedDesc = strings.ReplaceAll(cleanedDesc, "`", "'")

	// Clean up multiple spaces that might result from character removal
	cleanedDesc = strings.Join(strings.Fields(cleanedDesc), " ")

	return cleanedDesc
}

// cleanSchema recursively cleans JSON schemas for better LLM compatibility
func cleanSchema(schema map[string]interface{}) map[string]interface{} {
	if schema == nil {
		return schema
	}

	cleaned := make(map[string]interface{})
	for k, v := range schema {
		cleaned[k] = v
	}

	// Remove fields that may cause issues with some LLMs
	delete(cleaned, "title")
	delete(cleaned, "examples")
	delete(cleaned, "default")
	delete(cleaned, "$schema")

	// Clean description field - remove problematic unicode characters, emojis, and markdown
	if desc, ok := cleaned["description"].(string); ok {
		// Remove emojis and other non-ASCII characters that might confuse some LLMs
		cleanedDesc := strings.Map(func(r rune) rune {
			if r > 127 {
				return -1 // Remove non-ASCII characters
			}
			return r
		}, desc)

		// Remove markdown formatting that might confuse strict parsers
		// Remove **bold**
		cleanedDesc = strings.ReplaceAll(cleanedDesc, "**", "")
		// Remove __underline__
		cleanedDesc = strings.ReplaceAll(cleanedDesc, "__", "")
		// Remove *italic*
		cleanedDesc = strings.ReplaceAll(cleanedDesc, "*", "")
		// Remove backticks
		cleanedDesc = strings.ReplaceAll(cleanedDesc, "`", "'")

		// Clean up multiple spaces that might result from character removal
		cleanedDesc = strings.Join(strings.Fields(cleanedDesc), " ")
		cleaned["description"] = cleanedDesc
	}

	// Smart type injection
	if _, hasType := cleaned["type"]; !hasType {
		if _, hasProps := cleaned["properties"]; hasProps {
			cleaned["type"] = "object"
		} else if _, hasItems := cleaned["items"]; hasItems {
			cleaned["type"] = "array"
		} else if _, hasAnyOf := cleaned["anyOf"]; !hasAnyOf {
			if _, hasAllOf := cleaned["allOf"]; !hasAllOf {
				if _, hasOneOf := cleaned["oneOf"]; !hasOneOf {
					// Heuristics based on description
					if desc, ok := cleaned["description"].(string); ok {
						descLower := strings.ToLower(desc)
						if strings.Contains(descLower, "list") || strings.Contains(descLower, "array") {
							cleaned["type"] = "array"
							if _, hasItems := cleaned["items"]; !hasItems {
								cleaned["items"] = map[string]interface{}{"type": "string"}
							}
						} else if strings.Contains(descLower, "number") || strings.Contains(descLower, "count") || strings.Contains(descLower, "integer") {
							cleaned["type"] = "integer"
						} else if strings.Contains(descLower, "boolean") || strings.Contains(descLower, "flag") {
							cleaned["type"] = "boolean"
						} else {
							cleaned["type"] = "string"
						}
					} else {
						cleaned["type"] = "string"
					}
				}
			}
		}
	}

	// For object types, ensure additionalProperties is set to false and properties exists
	// This is required by some LLMs like Gemini for proper schema validation
	if schemaType, ok := cleaned["type"].(string); ok && schemaType == "object" {
		if _, hasAdditionalProps := cleaned["additionalProperties"]; !hasAdditionalProps {
			cleaned["additionalProperties"] = false
		}
		// Ensure properties field exists (even if empty) for strict schema validators
		if _, hasProps := cleaned["properties"]; !hasProps {
			cleaned["properties"] = make(map[string]interface{})
		}
	}

	// Recursive cleanup
	if props, ok := cleaned["properties"].(map[string]interface{}); ok {
		cleanedProps := make(map[string]interface{})
		for k, v := range props {
			if propMap, ok := v.(map[string]interface{}); ok {
				cleanedProps[k] = cleanSchema(propMap)
			} else {
				cleanedProps[k] = v
			}
		}
		cleaned["properties"] = cleanedProps
	}

	if items, ok := cleaned["items"].(map[string]interface{}); ok {
		cleaned["items"] = cleanSchema(items)
	}

	if anyOf, ok := cleaned["anyOf"].([]interface{}); ok {
		cleanedAnyOf := make([]interface{}, len(anyOf))
		for i, item := range anyOf {
			if itemMap, ok := item.(map[string]interface{}); ok {
				cleanedAnyOf[i] = cleanSchema(itemMap)
			} else {
				cleanedAnyOf[i] = item
			}
		}
		cleaned["anyOf"] = cleanedAnyOf
	}

	return cleaned
}

func main() {
	flag.StringVar(&mcpServerURL, "mcp-url", "http://localhost:8090/mcp", "MCP server URL")
	flag.StringVar(&model, "model", "", "Model to use (e.g., gpt-4, claude-3-5-sonnet-20241022, gemini-2.5-flash)")
	flag.IntVar(&maxTurns, "max-turns", 5, "Maximum number of conversation turns")
	flag.StringVar(&apiBaseURL, "api-base-url", "", "API base URL (OpenAI-compatible endpoint)")
	flag.StringVar(&systemPrompt, "system-prompt", "You are a helpful assistant with access to tools.", "System prompt for the assistant")
	flag.Parse()

	// Validate required flags
	if apiBaseURL == "" {
		fmt.Println("Error: -api-base-url flag is required")
		fmt.Println("Examples:")
		fmt.Println("  OpenAI: https://api.openai.com/v1")
		fmt.Println("  Anthropic: https://api.anthropic.com/v1")
		fmt.Println("  Google: https://generativelanguage.googleapis.com/v1beta/openai")
		os.Exit(1)
	}

	if model == "" {
		fmt.Println("Error: -model flag is required")
		fmt.Println("Examples:")
		fmt.Println("  OpenAI: gpt-4, gpt-3.5-turbo")
		fmt.Println("  Anthropic: claude-3-5-sonnet-20241022")
		fmt.Println("  Google: gemini-2.5-flash, gemini-2.0-flash")
		os.Exit(1)
	}

	apiKey := os.Getenv("LLM_API_KEY")
	if apiKey == "" {
		fmt.Println("Error: LLM_API_KEY environment variable not set.")
		os.Exit(1)
	}

	ctx := context.Background()

	// Setup OpenAI-compatible client with custom HTTP client for logging
	config := openai.DefaultConfig(apiKey)
	config.BaseURL = apiBaseURL
	config.HTTPClient = &http.Client{
		Transport: &LoggingRoundTripper{
			wrapped: http.DefaultTransport,
		},
	}
	llmClient := openai.NewClientWithConfig(config)

	fmt.Printf("🔌 Connecting to MCP Server via Streamable HTTP at %s...\n", mcpServerURL)
	fmt.Printf("🤖 Using Model: %s\n", model)
	fmt.Printf("🌐 API Base URL: %s\n", apiBaseURL)
	fmt.Println("📡 Traffic logging enabled.")

	// Create MCP client
	mcpClient, err := client.NewStreamableHttpClient(mcpServerURL)
	if err != nil {
		fmt.Printf("Failed to create MCP client: %v\n", err)
		os.Exit(1)
	}

	if err := mcpClient.Start(ctx); err != nil {
		fmt.Printf("Failed to start MCP client: %v\n", err)
		os.Exit(1)
	}
	defer mcpClient.Close()

	// Initialize client
	_, err = mcpClient.Initialize(ctx, mcp.InitializeRequest{
		Params: struct {
			ProtocolVersion string                 `json:"protocolVersion"`
			Capabilities    mcp.ClientCapabilities `json:"capabilities"`
			ClientInfo      mcp.Implementation     `json:"clientInfo"`
		}{
			ProtocolVersion: mcp.LATEST_PROTOCOL_VERSION,
			ClientInfo: mcp.Implementation{
				Name:    "mcp-talker-go",
				Version: "0.1.0",
			},
		},
	})
	if err != nil {
		fmt.Printf("Failed to initialize MCP client: %v\n", err)
		os.Exit(1)
	}

	// List available tools
	toolsResult, err := mcpClient.ListTools(ctx, mcp.ListToolsRequest{})
	if err != nil {
		fmt.Printf("Failed to list tools: %v\n", err)
		os.Exit(1)
	}

	// Convert MCP tools to OpenAI format with cleaned schemas
	// Keep mapping from sanitized names to original names for tool calls
	toolNameMap := make(map[string]string)
	var openaiTools []openai.Tool
	for _, tool := range toolsResult.Tools {
		// Marshal InputSchema to JSON and unmarshal to map for cleaning
		schemaBytes, err := json.Marshal(tool.InputSchema)
		if err != nil {
			fmt.Printf("Warning: Failed to marshal schema for tool %s: %v\n", tool.Name, err)
			continue
		}

		var paramsMap map[string]interface{}
		if err := json.Unmarshal(schemaBytes, &paramsMap); err != nil {
			fmt.Printf("Warning: Failed to unmarshal schema for tool %s: %v\n", tool.Name, err)
			continue
		}

		cleanedParams := cleanSchema(paramsMap)

		// Clean tool description using the same logic
		cleanedDescription := cleanToolDescription(tool.Description)

		// Sanitize tool name for strict LLM validators like Gemini
		sanitizedName := sanitizeToolName(tool.Name)
		toolNameMap[sanitizedName] = tool.Name

		openaiTools = append(openaiTools, openai.Tool{
			Type: openai.ToolTypeFunction,
			Function: &openai.FunctionDefinition{
				Name:        sanitizedName,
				Description: cleanedDescription,
				Parameters:  cleanedParams,
			},
		})
	}

	fmt.Printf("✅ Connected! Loaded %d tools.\n", len(openaiTools))
	fmt.Println("💬 Ready to chat. Type 'quit' to exit.\n")

	// Initialize conversation
	messages := []openai.ChatCompletionMessage{
		{
			Role:    openai.ChatMessageRoleSystem,
			Content: systemPrompt,
		},
	}

	scanner := bufio.NewScanner(os.Stdin)

	for {
		fmt.Print("\nYou: ")
		if !scanner.Scan() {
			break
		}

		userInput := strings.TrimSpace(scanner.Text())
		if userInput == "" {
			continue
		}
		if strings.ToLower(userInput) == "quit" || strings.ToLower(userInput) == "exit" {
			break
		}

		messages = append(messages, openai.ChatCompletionMessage{
			Role:    openai.ChatMessageRoleUser,
			Content: userInput,
		})

		// Agent loop with auto-retry
		for turn := 0; turn < maxTurns; turn++ {
			req := openai.ChatCompletionRequest{
				Model:    model,
				Messages: messages,
			}
			if len(openaiTools) > 0 {
				req.Tools = openaiTools
			}

			resp, err := llmClient.CreateChatCompletion(ctx, req)
			if err != nil {
				fmt.Printf("❌ API Error: %v\n", err)
				break
			}

			if len(resp.Choices) == 0 {
				fmt.Println("❌ No response from API")
				break
			}

			responseMsg := resp.Choices[0].Message
			toolCalls := responseMsg.ToolCalls

			if len(toolCalls) > 0 {
				messages = append(messages, responseMsg)

				for _, toolCall := range toolCalls {
					sanitizedName := toolCall.Function.Name
					fmt.Printf("  ⚡ Executing: %s...\n", sanitizedName)

					var funcArgs map[string]interface{}
					if err := json.Unmarshal([]byte(toolCall.Function.Arguments), &funcArgs); err != nil {
						fmt.Printf("  ❌ Failed to parse arguments: %v\n", err)
						continue
					}

					// Map sanitized name back to original MCP tool name
					originalName, found := toolNameMap[sanitizedName]
					if !found {
						fmt.Printf("  ❌ Unknown tool name: %s\n", sanitizedName)
						continue
					}

					// Call MCP tool with original name
					result, err := mcpClient.CallTool(ctx, mcp.CallToolRequest{
						Params: mcp.CallToolParams{
							Name:      originalName,
							Arguments: funcArgs,
						},
					})

					var contentText string
					isError := false

					if err != nil {
						contentText = fmt.Sprintf("Tool execution failed: %v", err)
						isError = true
					} else {
						// Extract text content using AsTextContent helper
						var textParts []string
						for _, content := range result.Content {
							if textContent, ok := mcp.AsTextContent(content); ok {
								textParts = append(textParts, textContent.Text)
							}
						}
						contentText = strings.Join(textParts, "")

						// Check IsError field from result
						isError = result.IsError

						// Also check for validation errors in text
						if strings.Contains(contentText, "literal_error") || strings.Contains(strings.ToLower(contentText), "validation error") {
							isError = true
						}
					}

					status := "Success"
					if isError {
						status = "Error"
					}

					messages = append(messages, openai.ChatCompletionMessage{
						Role:       openai.ChatMessageRoleTool,
						Content:    contentText,
						ToolCallID: toolCall.ID,
					})

					display := strings.ReplaceAll(contentText, "\n", " ")
					if len(display) > 80 {
						display = display[:80] + "..."
					}
					fmt.Printf("  ✅ Result (%s): %s\n", status, display)
				}

				// Continue loop to let LLM process tool results
				continue
			} else {
				// Final answer
				finalText := responseMsg.Content
				fmt.Printf("\nAssistant: %s\n", finalText)
				messages = append(messages, openai.ChatCompletionMessage{
					Role:    openai.ChatMessageRoleAssistant,
					Content: finalText,
				})
				break
			}
		}
	}

	fmt.Println("\nGoodbye!")
}
