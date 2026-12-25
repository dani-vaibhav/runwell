import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { CitationList } from "./citations";

describe("CitationList", () => {
  it("shows short source mentions instead of full chunk text", () => {
    const longChunk =
      "timestamp,service,environment,status,latency_ms,error_rate_percent,healthy_replicas,total_replicas 2026-11-15T09:00:00Z checkout-api production healthy 112";
    render(
      <CitationList
        citations={[
          { chunk_id: "c1", document_id: "d1", filename: "service-health.csv", content: longChunk, score: 0.9 },
          { chunk_id: "c2", document_id: "d2", filename: "checkout-architecture.png", content: "Checkout API architecture", score: 0.8 },
          { chunk_id: "c3", document_id: "d2", filename: "checkout-architecture.png", content: "Payment provider flow", score: 0.7 },
        ]}
      />,
    );

    expect(screen.getByRole("button", { name: "service-health.csv citation" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "checkout-architecture.png citation" })).toBeTruthy();
    expect(screen.getByText("[2] checkout-architecture.png · 2 excerpts")).toBeTruthy();
    expect(screen.queryByText(longChunk)).toBeNull();
    expect(screen.getAllByRole("tooltip")[0]?.textContent?.endsWith("...")).toBe(true);
  });
});
