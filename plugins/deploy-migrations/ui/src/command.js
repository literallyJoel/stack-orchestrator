/**
 * A command is typed one argument per line, so an argument can hold spaces and
 * quotes as they are and nothing is parsed. Blank lines are dropped.
 */
export function splitCommand(text) {
  return text
    .split("\n")
    .map((line) => line.trim())
    .filter(Boolean);
}

export const joinCommand = (command) => command.join("\n");
