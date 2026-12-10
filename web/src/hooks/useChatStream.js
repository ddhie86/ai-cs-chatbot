// SPDX-License-Identifier: MIT
// Copyright (c) 2026 Dedy Setiawan
import { useState, useEffect, useCallback, useRef } from "react";

const STORAGE_KEY = "customer_service_session_id";
const ACCESS_TOKEN_KEY = "customer_service_access_token";

function createAccessToken() {
  const bytes = crypto.getRandomValues(new Uint8Array(32));
  const binary = Array.from(bytes, (byte) => String.fromCharCode(byte)).join("");
  return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/g, "");
}

function getOrCreateSession() {
  let sessionId = localStorage.getItem(STORAGE_KEY);
  let accessToken = localStorage.getItem(ACCESS_TOKEN_KEY);
  if (!sessionId || !accessToken || !/^[A-Za-z0-9_-]{43}$/.test(accessToken)) {
    sessionId = crypto.randomUUID();
    accessToken = createAccessToken();
    localStorage.setItem(STORAGE_KEY, sessionId);
    localStorage.setItem(ACCESS_TOKEN_KEY, accessToken);
  }
  return { id: sessionId, accessToken };
}

export function useChatStream() {
  const [session, setSession] = useState(getOrCreateSession);
  const { id: sessionId, accessToken } = session;
  const [messages, setMessages] = useState([]);
  const [isLoading, setIsLoading] = useState(false);
  const [isHistoryLoading, setIsHistoryLoading] = useState(true);
  const [needsHuman, setNeedsHuman] = useState(false);
  const [errorMsg, setErrorMsg] = useState(null);
  const abortControllerRef = useRef(null);

  useEffect(() => {
    const controller = new AbortController();
    let active = true;
    setIsHistoryLoading(true);
    setNeedsHuman(false);

    fetch(`/api/v1/chat/history/${encodeURIComponent(sessionId)}`, {
      headers: { Authorization: `Bearer ${accessToken}` },
      signal: controller.signal,
    })
      .then(async (response) => {
        if (response.status === 404) return null;
        if (!response.ok) {
          throw new Error(`Gagal memuat riwayat (${response.status})`);
        }
        return response.json();
      })
      .then((history) => {
        if (!active || !history) return;
        const historyMessages = Array.isArray(history.messages) ? history.messages : [];
        setMessages(
          historyMessages.map((message) => ({
            id: String(message.id),
            role: message.role,
            content:
              message.role === "model"
                ? message.content.replace(/\[ESCALATE_TO_HUMAN\]/g, "").trimStart()
                : message.content,
          }))
        );
        setNeedsHuman(
          history.status === "escalated" ||
            historyMessages.some((message) => message.is_escalated)
        );
      })
      .catch((err) => {
        if (active && err.name !== "AbortError") {
          setErrorMsg(err.message || "Gagal memuat riwayat percakapan.");
        }
      })
      .finally(() => {
        if (active) setIsHistoryLoading(false);
      });

    return () => {
      active = false;
      controller.abort();
    };
  }, [sessionId, accessToken]);

  const resetSession = useCallback(() => {
    if (abortControllerRef.current) {
      abortControllerRef.current.abort();
    }
    const newSession = { id: crypto.randomUUID(), accessToken: createAccessToken() };
    localStorage.setItem(STORAGE_KEY, newSession.id);
    localStorage.setItem(ACCESS_TOKEN_KEY, newSession.accessToken);
    setSession(newSession);
    setMessages([]);
    setNeedsHuman(false);
    setErrorMsg(null);
    setIsLoading(false);
  }, []);

  const sendMessage = useCallback(async (content) => {
    if (!content.trim() || isLoading || isHistoryLoading) return;

    setErrorMsg(null);
    setIsLoading(true);
    abortControllerRef.current = new AbortController();

    const userMsg = { id: crypto.randomUUID(), role: "user", content };
    const botMsgId = crypto.randomUUID();
    const initialBotMsg = { id: botMsgId, role: "model", content: "" };

    setMessages((prev) => [...prev, userMsg, initialBotMsg]);

    try {
      const response = await fetch("/api/v1/chat/stream", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          Authorization: `Bearer ${accessToken}`,
        },
        body: JSON.stringify({ conversation_id: sessionId, message: content }),
        signal: abortControllerRef.current.signal,
      });

      if (response.status === 429) {
        throw new Error("Terlalu banyak permintaan. Mohon tunggu beberapa detik sebelum mencoba kembali.");
      }
      if (!response.ok) {
        throw new Error(`Terjadi kesalahan server (${response.status})`);
      }

      const reader = response.body.getReader();
      const decoder = new TextDecoder("utf-8");
      let streamBuffer = "";
      let accumulatedText = "";
      let streamError = null;

      while (true) {
        const { value, done } = await reader.read();
        if (done) break;

        streamBuffer += decoder.decode(value, { stream: true });
        const events = streamBuffer.split("\n\n");
        streamBuffer = events.pop() || "";

        for (const evt of events) {
          const trimmed = evt.trim();
          if (!trimmed.startsWith("data: ")) continue;

          const jsonStr = trimmed.slice(6);
          try {
            const parsed = JSON.parse(jsonStr);
            if (parsed.error) { streamError = parsed.error; continue; }
            if (parsed.chunk) {
              accumulatedText += parsed.chunk;
              const cleanText = accumulatedText.replace(/\[ESCALATE_TO_HUMAN\]/g, "").trimStart();
              setMessages((prev) =>
                prev.map((msg) => (msg.id === botMsgId ? { ...msg, content: cleanText } : msg))
              );
            }
            if (parsed.done) {
              if (parsed.needs_human) {
                setNeedsHuman(true);
              }
            }
          } catch (e) {
            console.error("Gagal melakukan parse frame JSON SSE:", e);
          }
        }
      }
      if (streamError) throw new Error(streamError);
    } catch (err) {
      if (err.name !== "AbortError") {
        setErrorMsg(err.message || "Gagal menghubungkan ke layanan chat.");
        setMessages((prev) =>
          prev.map((msg) =>
            msg.id === botMsgId && !msg.content
              ? { ...msg, content: "Maaf, terjadi gangguan koneksi jaringan. Silakan coba sesaat lagi." }
              : msg
          )
        );
      }
    } finally {
      setIsLoading(false);
    }
  }, [sessionId, accessToken, isLoading, isHistoryLoading]);

  return {
    sessionId,
    messages,
    isLoading,
    isHistoryLoading,
    needsHuman,
    errorMsg,
    sendMessage,
    resetSession,
  };
}
