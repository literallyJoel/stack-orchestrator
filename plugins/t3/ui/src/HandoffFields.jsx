import { useEffect } from "react";
import { Select } from "@stack-orchestrator/ui-sdk";
import { modelKey } from "./parts.jsx";
import "./style.css";

/**
 * The T3 part of the handoff form: the project the thread runs in, and its
 * model. options is t3.Options' answer; choice goes to t3 as the handoff's
 * choice.
 */
export default function HandoffFields({ repo, options, choice, onChange }) {
  // A sign-in with no enabled models sends null, not an empty list.
  const models = options.models ?? [];
  const { project } = options;
  const selected = models.find((m) => modelKey(m) === modelKey(choice)) ?? models[0];

  // What the fields show until something else is picked: the first model, and
  // a new project for a folder T3 has none for. One update, so neither part
  // overwrites the other.
  useEffect(() => {
    if (!selected) return;
    const shown = {
      providerInstanceId: selected.providerInstanceId,
      model: selected.model,
      createProject: !project && !choice.noProject,
    };
    if (Object.keys(shown).some((k) => shown[k] !== choice[k])) onChange({ ...choice, ...shown });
  }, [selected, project, choice, onChange]);

  if (options.problem) return <p className="text-sm text-muted-foreground">{options.problem}.</p>;

  return (
    <>
      {project ? (
        <p className="text-sm">
          Runs in the T3 project <span className="font-medium">{project.title}</span>, matched to this folder.
        </p>
      ) : (
        <fieldset className="flex flex-col gap-2 text-sm">
          <legend className="font-medium">No T3 project is set up for this folder</legend>
          <label className="flex items-start gap-2">
            <input
              type="radio"
              name="no-project"
              checked={!choice.noProject}
              onChange={() => onChange({ ...choice, noProject: false })}
              className="mt-1"
            />
            <span>
              Create a T3 project for {repo.name}
              <span className="block text-xs text-muted-foreground">The thread runs in the repo folder, like any other project.</span>
            </span>
          </label>
          <label className="flex items-start gap-2">
            <input
              type="radio"
              name="no-project"
              checked={choice.noProject}
              onChange={() => onChange({ ...choice, noProject: true })}
              className="mt-1"
            />
            <span>
              No project
              <span className="block text-xs text-muted-foreground">
                The thread starts in a scratch folder, and is told to work in {repo.path}.
              </span>
            </span>
          </label>
        </fieldset>
      )}
      <label className="flex flex-col gap-1 text-sm">
        <span className="font-medium">Model</span>
        <Select
          value={selected ? modelKey(selected) : ""}
          onChange={(key) => {
            const m = models.find((m) => modelKey(m) === key);
            onChange({ ...choice, providerInstanceId: m.providerInstanceId, model: m.model });
          }}
        >
          {models.map((m) => (
            <option key={modelKey(m)} value={modelKey(m)}>
              {m.label} ({m.providerName})
            </option>
          ))}
        </Select>
      </label>
    </>
  );
}
