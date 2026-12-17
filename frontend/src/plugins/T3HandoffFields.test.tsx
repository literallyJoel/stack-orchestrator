// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import HandoffFields from "../../../plugins/t3/ui/src/HandoffFields.jsx";

const sdk = vi.hoisted(() => ({ call: vi.fn() }));
vi.mock("@/plugins/dialogs", () => ({ openDialog: vi.fn() }));
vi.mock("@stack-orchestrator/ui-sdk", async () => ({ ...sdk, ...(await import("@/plugins/parts")) }));

const repo = { name: "shop", path: "/work/shop" };
const fast = { providerInstanceId: "p", providerName: "Example", model: "fast", label: "Fast" };
const deep = { providerInstanceId: "p", providerName: "Example", model: "deep", label: "Deep" };
const noChoice = { projectId: "", providerInstanceId: "", model: "", noProject: false };

/** Holds the choice as the handoff form does, and shows it for the test to read. */
function Form({ options }: { options: object }) {
  const [choice, setChoice] = useState<unknown>(noChoice);
  return (
    <>
      <HandoffFields provider="t3" repo={repo} options={options} choice={choice} onChange={setChoice} />
      <output data-testid="choice">{JSON.stringify(choice)}</output>
    </>
  );
}
const choiceOf = () => JSON.parse(screen.getByTestId("choice").textContent!);

describe("T3 handoff fields", () => {
  beforeEach(() => vi.clearAllMocks());

  it("chooses the first model until another is picked", async () => {
    render(<Form options={{ project: { id: "p1", title: "Shop" }, models: [fast, deep] }} />);
    expect(screen.getByText("Shop")).toBeTruthy();
    expect(choiceOf()).toMatchObject({ providerInstanceId: "p", model: "fast", createProject: false });
    await userEvent.selectOptions(screen.getByLabelText("Model"), "p|deep");
    expect(choiceOf()).toMatchObject({ providerInstanceId: "p", model: "deep" });
  });

  it("plans a new T3 project for a folder without one", () => {
    render(<Form options={{ project: null, models: [fast] }} />);
    expect(choiceOf()).toMatchObject({ projectId: "", noProject: false, createProject: true });
    // The project is added when the handoff starts, so a form left unsent adds none.
    expect(sdk.call).not.toHaveBeenCalled();
  });

  it("starts in a scratch folder when asked for no project", async () => {
    render(<Form options={{ project: null, models: [fast] }} />);
    await userEvent.click(screen.getByLabelText(/No project/));
    expect(choiceOf()).toMatchObject({ noProject: true, createProject: false });
    await userEvent.click(screen.getByLabelText(/Create a T3 project for shop/));
    expect(choiceOf()).toMatchObject({ noProject: false, createProject: true });
  });
});
