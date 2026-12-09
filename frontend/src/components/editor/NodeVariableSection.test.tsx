// @vitest-environment jsdom

import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { createBlankDesign, createNode } from "@hc/schema";
import { replayNamedTemplate, storedTemplateFields } from "@/lib/namedTemplates";
import { useEditor } from "@/store/editor";

vi.mock("@/lib/sdk", () => ({
  oc: {
    namedTemplateCapabilities: () => Promise.resolve({ kinds: { properties: [{ path: "alt", type: "string" }] }, reserved: ["alt"] }),
    namedTemplateFields: () => Promise.resolve({ fields: [], revision: "initial" }),
  },
}));

const { NodeVariableSection } = await import("./NodeVariableSection");
afterEach(cleanup);

function fixture() {
  const file = createBlankDesign({ title: "Test", width: 800, height: 600 });
  const node = createNode("shape", { id: "shape", locked: false });
  file.pages[0].children.push(node);
  return file;
}

describe("named template properties", () => {
  it("keeps an invalid draft local and saves a valid name through undoable document metadata", async () => {
    useEditor.getState().loadDoc(fixture());
    function Panel() {
      useEditor((state) => state.rev);
      const file = useEditor.getState().doc;
      const [node] = file.pages[0].children;
      return node ? <NodeVariableSection node={node} file={file} locked={false} /> : null;
    }
    const fields = () => storedTemplateFields(useEditor.getState().doc);
    render(<Panel />);
    const input = screen.getByRole<HTMLInputElement>("textbox", { name: "Variable" });
    await waitFor(() => expect(input.disabled).toBe(false));
    fireEvent.change(input, { target: { value: "main.alt" } });
    fireEvent.blur(input);
    expect(screen.getByRole("alert").textContent).toContain("reserved");
    expect(input.value).toBe("main.alt");
    expect(fields()).toHaveLength(0);
    fireEvent.change(input, { target: { value: "main.box" } });
    fireEvent.blur(input);
    expect(fields()[0]).toMatchObject({ nodeId: "shape", variable: "main.box", legacy: false });
    expect(screen.getByText("main.box.alt")).toBeTruthy();

    act(() => {
      useEditor.getState().select(["shape"]);
      useEditor.getState().deleteSelection();
    });
    expect(fields()).toHaveLength(0);
    act(() => useEditor.getState().undo());
    expect(fields()[0].variable).toBe("main.box");
    act(() => useEditor.getState().undo());
    expect(fields()).toHaveLength(0);
  });

  it("replays named changes over unrelated live edits and refuses conflicting changes atomically", () => {
    const file = fixture();
    const [node] = file.pages[0].children;
    node.name = "Renamed by a collaborator";
    const patch = {
      op: "applyNamedTemplate" as const,
      bindings: [{ id: node.id, after: { nodeId: node.id, variable: "main.box", kind: "properties", legacy: false } }],
      nodes: [{ id: node.id, before: { altText: null }, after: { altText: "Caption" } }],
    };
    node.altText = "Edited concurrently";
    expect(replayNamedTemplate(file, "edit-1", patch).status).toBe("failed");
    expect(storedTemplateFields(file)).toEqual([]);
    delete node.altText;
    expect(replayNamedTemplate(file, "edit-1", patch).status).toBe("applied");
    expect(node.name).toBe("Renamed by a collaborator");
    expect(node.altText).toBe("Caption");
    node.altText = "Newer caption";
    expect(replayNamedTemplate(file, "edit-1", patch).status).toBe("present");
    expect(node.altText).toBe("Newer caption");
  });

  it("keeps a concurrent binding when a pending API assignment would overlap it", () => {
    const file = fixture();
    file.pages[0].children.push(createNode("shape", { id: "local" }));
    const current = [{ nodeId: "local", variable: "main", kind: "properties", legacy: false }];
    file.meta.brandEditableFields = current;
    expect(replayNamedTemplate(file, "remote", {
      op: "applyNamedTemplate",
      bindings: [{ id: "shape", after: { nodeId: "shape", variable: "main.card", kind: "properties", legacy: false } }],
    }).status).toBe("failed");
    expect(storedTemplateFields(file)).toEqual(current);
  });
});
