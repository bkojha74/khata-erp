"use client";

import React from "react";

interface ErrorBoundaryState {
  hasError: boolean;
  message: string;
}

export class ErrorBoundary extends React.Component<{ children: React.ReactNode }, ErrorBoundaryState> {
  constructor(props: { children: React.ReactNode }) {
    super(props);
    this.state = { hasError: false, message: "" };
  }

  static getDerivedStateFromError(error: unknown): ErrorBoundaryState {
    return {
      hasError: true,
      message: error instanceof Error ? error.message : "An unexpected interface error occurred."
    };
  }

  render() {
    if (this.state.hasError) {
      return (
        <div className="kh-card" role="alert" style={{ maxWidth: 560, margin: "32px auto", padding: 24, display: "grid", gap: 12 }}>
          <h3 style={{ margin: 0, color: "#991B1B" }}>Something went wrong rendering this view</h3>
          <p style={{ margin: 0, fontSize: 13, color: "var(--brand-muted)" }}>{this.state.message}</p>
          <div style={{ display: "flex", gap: 8 }}>
            <button
              type="button"
              className="kh-btn"
              onClick={() => {
                this.setState({ hasError: false, message: "" });
                if (typeof window !== "undefined") window.location.reload();
              }}
            >
              Reload Workspace
            </button>
          </div>
        </div>
      );
    }
    return this.props.children;
  }
}
