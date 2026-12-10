// SPDX-License-Identifier: MIT
// Copyright (c) 2026 Dedy Setiawan
package ai

import (
	"context"
	"fmt"

	"google.golang.org/genai"
)

type AIService interface {
	EmbedText(ctx context.Context, text string) ([]float32, error)
	StreamChat(
		ctx context.Context,
		systemInstruction string,
		history []*genai.Content,
		userMessage string,
		onChunk func(chunk string) error,
	) error
}

type geminiClient struct {
	client                *genai.Client
	chatModel, embedModel string
}

func NewGeminiClient(ctx context.Context, apiKey, chatModel, embedModel string) (AIService, error) {
	client, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey:  apiKey,
		Backend: genai.BackendGeminiAPI,
	})
	if err != nil {
		return nil, fmt.Errorf("gagal menginisialisasi Google GenAI client: %w", err)
	}
	return &geminiClient{client: client, chatModel: chatModel, embedModel: embedModel}, nil
}

func (g *geminiClient) EmbedText(ctx context.Context, text string) ([]float32, error) {
	dim := int32(768)
	resp, err := g.client.Models.EmbedContent(ctx, g.embedModel, []*genai.Content{
		{
			Parts: []*genai.Part{
				{Text: text},
			},
		},
	}, &genai.EmbedContentConfig{
		OutputDimensionality: &dim,
	})
	if err != nil {
		return nil, fmt.Errorf("error generate embedding: %w", err)
	}
	if len(resp.Embeddings) == 0 || resp.Embeddings[0] == nil {
		return nil, fmt.Errorf("embedding kosong dari provider")
	}
	return resp.Embeddings[0].Values, nil
}

func (g *geminiClient) StreamChat(
	ctx context.Context,
	systemInstruction string,
	history []*genai.Content,
	userMessage string,
	onChunk func(chunk string) error,
) error {
	contents := make([]*genai.Content, 0, len(history)+1)
	contents = append(contents, history...)
	contents = append(contents, &genai.Content{
		Role: "user",
		Parts: []*genai.Part{
			{Text: userMessage},
		},
	})

	temperature := float32(0.15)
	cfg := &genai.GenerateContentConfig{
		Temperature: &temperature,
		SystemInstruction: &genai.Content{
			Role: "system",
			Parts: []*genai.Part{
				{Text: systemInstruction},
			},
		},
	}

	stream := g.client.Models.GenerateContentStream(ctx, g.chatModel, contents, cfg)
	for resp, err := range stream {
		if err != nil {
			return fmt.Errorf("error membaca model stream: %w", err)
		}
		for _, candidate := range resp.Candidates {
			if candidate.Content == nil {
				continue
			}
			for _, part := range candidate.Content.Parts {
				if part.Text != "" {
					if err := onChunk(part.Text); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}
