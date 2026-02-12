package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
)

type ReadParams struct {
	FilePath string `json:"file_path"`
}

type WriteParams struct {
	FilePath string `json:"file_path"`
	Content  string `json:"content"`
}

type BashParams struct {
	Command string `json:"command"`
}

func main() {
	var prompt string
	flag.StringVar(&prompt, "p", "", "Prompt to send to LLM")
	flag.Parse()

	if prompt == "" {
		panic("Prompt must not be empty")
	}

	apiKey := os.Getenv("OPENROUTER_API_KEY")
	baseUrl := os.Getenv("OPENROUTER_BASE_URL")
	if baseUrl == "" {
		baseUrl = "https://openrouter.ai/api/v1"
	}

	if apiKey == "" {
		panic("Env variable OPENROUTER_API_KEY not found")
	}

	client := openai.NewClient(option.WithAPIKey(apiKey), option.WithBaseURL(baseUrl))
	params := openai.ChatCompletionNewParams{
		Model: "anthropic/claude-haiku-4.5",
		Messages: []openai.ChatCompletionMessageParamUnion{
			{
				OfUser: &openai.ChatCompletionUserMessageParam{
					Content: openai.ChatCompletionUserMessageParamContentUnion{
						OfString: openai.String(prompt),
					},
				},
			},
		},
		Tools: []openai.ChatCompletionToolUnionParam{
			openai.ChatCompletionFunctionTool(openai.FunctionDefinitionParam{
				Name:        "Read",
				Description: openai.String("Read and return the contents of a file"),
				Parameters: openai.FunctionParameters{
					"type": "object",
					"properties": map[string]any{
						"file_path": map[string]any{
							"type":        "string",
							"description": "The path to the file to read",
						},
					},
					"required": []string{"file_path"},
				},
			}),
			openai.ChatCompletionFunctionTool(openai.FunctionDefinitionParam{
				Name:        "Write",
				Description: openai.String("Write content to a file"),
				Parameters: openai.FunctionParameters{
					"type": "object",
					"properties": map[string]any{
						"file_path": map[string]any{
							"type":        "string",
							"description": "The path of the file to write to",
						},
						"content": map[string]any{
							"type":        "string",
							"description": "The content to write to the file",
						},
					},
					"required": []string{"file_path", "content"},
				},
			}),
			openai.ChatCompletionFunctionTool(openai.FunctionDefinitionParam{
				Name:        "Bash",
				Description: openai.String("Execute a shell command"),
				Parameters: openai.FunctionParameters{
					"type": "object",
					"properties": map[string]any{
						"command": map[string]any{
							"type":        "string",
							"description": "The command to execute",
						},
					},
					"required": []string{"command"},
				},
			}),
		},
	}

	for {
		resp, err := client.Chat.Completions.New(context.Background(), params)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
		if len(resp.Choices) == 0 {
			panic("No choices in response")
		}

		msg := resp.Choices[0].Message
		if resp.Choices[0].FinishReason == "stop" {
			fmt.Print(msg.Content)
			break
		}

		toolCallsParam := make([]openai.ChatCompletionMessageToolCallUnionParam, len(msg.ToolCalls))
		for i := range msg.ToolCalls {
			toolCallsParam[i] = openai.ChatCompletionMessageToolCallUnionParam{
				OfFunction: &openai.ChatCompletionMessageFunctionToolCallParam{
					ID: msg.ToolCalls[i].ID,
					Function: openai.ChatCompletionMessageFunctionToolCallFunctionParam{
						Name:      msg.ToolCalls[i].Function.Name,
						Arguments: msg.ToolCalls[i].Function.Arguments,
					},
				},
			}
		}

		params.Messages = append(params.Messages, openai.ChatCompletionMessageParamUnion{
			OfAssistant: &openai.ChatCompletionAssistantMessageParam{
				Content: openai.ChatCompletionAssistantMessageParamContentUnion{
					OfString: openai.String(msg.Content),
				},
				ToolCalls: toolCallsParam,
			},
		})
		for _, call := range msg.ToolCalls {
			switch call.Function.Name {
			case "Read":
				var args ReadParams
				if err := json.Unmarshal([]byte(call.Function.Arguments), &args); err != nil {
					log.Fatal(err)
				}
				f, err := os.ReadFile(args.FilePath)
				if err != nil {
					log.Fatal(err)
				}
				params.Messages = append(params.Messages, openai.ToolMessage(string(f), call.ID))

			case "Write":
				var args WriteParams
				if err := json.Unmarshal([]byte(call.Function.Arguments), &args); err != nil {
					log.Fatal(err)
				}
				if err := os.WriteFile(args.FilePath, []byte(args.Content), 0660); err != nil {
					log.Fatal(err)
				}
				params.Messages = append(params.Messages, openai.ToolMessage("Write successful", call.ID))

			case "Bash":
				var args BashParams
				if err := json.Unmarshal([]byte(call.Function.Arguments), &args); err != nil {
					log.Fatal(err)
				}
				output, err := exec.Command("/bin/sh", "-c", args.Command).Output()
				if err != nil {
					output = []byte(err.Error())
				}
				params.Messages = append(params.Messages, openai.ToolMessage(string(output), call.ID))
			}
		}
	}
}
