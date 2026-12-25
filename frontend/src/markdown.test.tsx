import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { MarkdownMessage } from "./markdown";

describe("MarkdownMessage", () => {
  it("renders bold, lists, and paragraphs without markdown markers", () => {
    render(
      <MarkdownMessage
        text={"Checkout recovered.\n\n* **Latency** fell to 125ms\n* Error rate returned to 0.1%\n\nDone ✅"}
      />,
    );

    expect(screen.getByText("Checkout recovered.")).toBeTruthy();
    expect(screen.getByText("Latency").tagName).toBe("STRONG");
    expect(screen.queryByText("**Latency**")).toBeNull();
    expect(screen.getByText("Error rate returned to 0.1%").closest("li")).toBeTruthy();
    expect(screen.getByText("Done ✅")).toBeTruthy();
  });
});
