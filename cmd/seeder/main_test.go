// SPDX-License-Identifier: MIT
// Copyright (c) 2026 Dedy Setiawan
package main

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestChunkTextSplitsLongParagraphsWithOverlap(t *testing.T) {
	chunks := chunkText("abcdefgh", 5, 2)
	if len(chunks) != 2 || chunks[0] != "abcde" || chunks[1] != "defgh" {
		t.Fatalf("unexpected chunks: %#v", chunks)
	}
}

func TestChunkTextKeepsUnicodeValidAndWithinCharacterLimit(t *testing.T) {
	chunks := chunkText(strings.Repeat("🙂", 11), 4, 1)
	if len(chunks) < 2 {
		t.Fatalf("expected multiple chunks, got %#v", chunks)
	}
	for _, chunk := range chunks {
		if !utf8.ValidString(chunk) {
			t.Fatalf("chunk is not valid UTF-8: %q", chunk)
		}
		if got := utf8.RuneCountInString(chunk); got > 4 {
			t.Fatalf("chunk has %d runes, maximum is 4: %q", got, chunk)
		}
	}
}
