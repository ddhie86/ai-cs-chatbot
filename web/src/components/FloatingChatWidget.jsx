/* SPDX-License-Identifier: MIT */
/* Copyright (c) 2026 Dedy Setiawan */
import React, { useState, useRef, useEffect } from "react";
import ReactMarkdown from "react-markdown";
import { MessageSquare, X, Send, RotateCcw, AlertTriangle, ExternalLink } from "lucide-react";
import { useChatStream } from "../hooks/useChatStream";
import "./FloatingChatWidget.css";

export default function FloatingChatWidget({ brandName = "AutoCare", adminContact = "https://wa.me/628123456789" }) {
  const [isOpen, setIsOpen] = useState(false);
  const [input, setInput] = useState("");
  const { messages, isLoading, isHistoryLoading, needsHuman, errorMsg, sendMessage, resetSession } = useChatStream();
  const messagesEndRef = useRef(null);

  useEffect(() => {
    if (isOpen) {
      messagesEndRef.current?.scrollIntoView({ behavior: "smooth" });
    }
  }, [messages, isOpen]);

  const handleSend = (e) => {
    e.preventDefault();
    if (!input.trim() || isLoading || isHistoryLoading) return;
    sendMessage(input);
    setInput("");
  };

  return (
    <div className={`cs-chat-widget${isOpen ? " is-open" : ""}`}>
      {!isOpen && (
        <button
          onClick={() => setIsOpen(true)}
          style={{
            width: 56,
            height: 56,
            borderRadius: "50%",
            backgroundColor: "#2563eb",
            color: "#ffffff",
            border: "none",
            cursor: "pointer",
            display: "flex",
            alignItems: "center",
            justifyContent: "center",
            boxShadow: "0 4px 14px rgba(0,0,0,0.25)",
          }}
        >
          <MessageSquare size={26} />
        </button>
      )}

      {isOpen && (
        <div
          className="cs-chat-panel"
          style={{
            backgroundColor: "#ffffff",
            borderRadius: 16,
            boxShadow: "0 10px 30px rgba(0,0,0,0.18)",
            display: "flex",
            flexDirection: "column",
            overflow: "hidden",
            border: "1px solid #e2e8f0",
          }}
        >
          {/* Header */}
          <div
            style={{
              padding: "14px 18px",
              backgroundColor: "#1e293b",
              color: "#ffffff",
              display: "flex",
              alignItems: "center",
              justifyContent: "space-between",
            }}
          >
            <div>
              <strong style={{ fontSize: 15 }}>CS Virtual {brandName}</strong>
              <div style={{ fontSize: 11, color: "#94a3b8" }}>Respon instan & akurat 24/7</div>
            </div>
            <div style={{ display: "flex", gap: 8 }}>
              <button
                onClick={resetSession}
                title="Reset Sesi Percakapan"
                style={{ background: "transparent", border: "none", color: "#94a3b8", cursor: "pointer" }}
              >
                <RotateCcw size={18} />
              </button>
              <button
                onClick={() => setIsOpen(false)}
                style={{ background: "transparent", border: "none", color: "#ffffff", cursor: "pointer" }}
              >
                <X size={20} />
              </button>
            </div>
          </div>

          {/* Message list */}
          <div style={{ flex: 1, padding: 14, overflowY: "auto", display: "flex", flexDirection: "column", gap: 10 }}>
            {messages.length === 0 && (
              <div style={{ color: "#64748b", fontSize: 13, textAlign: "center", marginTop: 40 }}>
                Halo! Ada yang bisa kami bantu seputar layanan {brandName}?
              </div>
            )}
            {messages.map((m) => (
              <div
                key={m.id}
                style={{
                  alignSelf: m.role === "user" ? "flex-end" : "flex-start",
                  maxWidth: "84%",
                  padding: "10px 14px",
                  borderRadius: 12,
                  fontSize: 13,
                  lineHeight: 1.4,
                  backgroundColor: m.role === "user" ? "#2563eb" : "#f1f5f9",
                  color: m.role === "user" ? "#ffffff" : "#0f172a",
                }}
              >
                {m.role === "user" ? (
                  m.content
                ) : (
                  <ReactMarkdown>{m.content || "..."}</ReactMarkdown>
                )}
              </div>
            ))}
            {isLoading && <div style={{ fontSize: 12, color: "#64748b" }}>Sedang mengetik balasan...</div>}
            {isHistoryLoading && <div style={{ fontSize: 12, color: "#64748b" }}>Memuat riwayat percakapan...</div>}
            {errorMsg && (
              <div style={{ padding: 8, backgroundColor: "#fee2e2", color: "#b91c1c", fontSize: 12, borderRadius: 6 }}>
                {errorMsg}
              </div>
            )}
            <div ref={messagesEndRef} />
          </div>

          {/* Banner Eskalasi Human Handoff */}
          {needsHuman && (
            <div style={{ padding: "10px 14px", backgroundColor: "#fef3c7", borderTop: "1px solid #fde68a" }}>
              <div style={{ display: "flex", alignItems: "center", gap: 6, fontSize: 12, color: "#92400e", marginBottom: 6 }}>
                <AlertTriangle size={15} />
                <span>Perlu bantuan tim customer support kami?</span>
              </div>
              <a
                href={adminContact}
                target="_blank"
                rel="noreferrer"
                style={{
                  display: "flex",
                  alignItems: "center",
                  justifyContent: "center",
                  gap: 6,
                  width: "100%",
                  padding: "8px 0",
                  backgroundColor: "#16a34a",
                  color: "#ffffff",
                  borderRadius: 8,
                  fontSize: 12,
                  fontWeight: "bold",
                  textDecoration: "none",
                }}
              >
                <span>Hubungi Admin via WhatsApp / Tiket CS</span>
                <ExternalLink size={14} />
              </a>
            </div>
          )}

          {/* Input Box */}
          <form onSubmit={handleSend} style={{ display: "flex", borderTop: "1px solid #e2e8f0", padding: 8, gap: 6 }}>
            <input
              type="text"
              value={input}
              onChange={(e) => setInput(e.target.value)}
              placeholder="Tulis pesan pertanyaan..."
              disabled={isLoading || isHistoryLoading}
              style={{ flex: 1, padding: "8px 12px", border: "1px solid #cbd5e1", borderRadius: 8, fontSize: 13, outline: "none" }}
            />
            <button
              type="submit"
              disabled={isLoading || isHistoryLoading || !input.trim()}
              style={{
                backgroundColor: isLoading || isHistoryLoading || !input.trim() ? "#94a3b8" : "#2563eb",
                color: "#ffffff",
                border: "none",
                borderRadius: 8,
                padding: "0 14px",
                cursor: isLoading || isHistoryLoading || !input.trim() ? "not-allowed" : "pointer",
              }}
            >
              <Send size={16} />
            </button>
          </form>
        </div>
      )}
    </div>
  );
}
