// logger.ts writes one log line per call, to stderr only (spec R26).
// Line format: level=<level> msg="<message>" key=value …
// Callers pass only the method, id and run id as fields, never params, prompts, tool data or environment values.

// LogFields are the extra key=value pairs of one log line.
export type LogFields = Record<string, string | number>;

// Logger writes log lines at four levels.
export type Logger = {
  debug(message: string, fields?: LogFields): void;
  info(message: string, fields?: LogFields): void;
  warn(message: string, fields?: LogFields): void;
  error(message: string, fields?: LogFields): void;
};

// levelRanks orders the levels; a line is written when its rank is at least the chosen level's rank.
const levelRanks: Record<string, number> = { debug: 0, info: 1, warn: 2, error: 3 };

// defaultLevelName is used when FORGE_LOG_LEVEL is unset or not exactly one of the level names.
const defaultLevelName = "warn";

// createLogger builds a logger at the named level that hands each line to writeLine.
export function createLogger(levelName: string | undefined, writeLine: (line: string) => void): Logger {
  return new LevelLogger(rankOf(levelName), writeLine);
}

// LevelLogger writes the lines whose level is at or above its minimum level.
class LevelLogger implements Logger {
  private minimumRank: number;
  private writeLine: (line: string) => void;

  constructor(minimumRank: number, writeLine: (line: string) => void) {
    this.minimumRank = minimumRank;
    this.writeLine = writeLine;
  }

  debug(message: string, fields?: LogFields): void {
    this.log("debug", message, fields);
  }

  info(message: string, fields?: LogFields): void {
    this.log("info", message, fields);
  }

  warn(message: string, fields?: LogFields): void {
    this.log("warn", message, fields);
  }

  error(message: string, fields?: LogFields): void {
    this.log("error", message, fields);
  }

  private log(level: string, message: string, fields?: LogFields): void {
    if (levelRanks[level] < this.minimumRank) {
      return;
    }
    this.writeLine(formatLine(level, message, fields));
  }
}

// rankOf matches the level name exactly, like parseLogLevel in internal/logger/logger.go.
function rankOf(levelName: string | undefined): number {
  if (levelName !== undefined && Object.hasOwn(levelRanks, levelName)) {
    return levelRanks[levelName];
  }
  return levelRanks[defaultLevelName];
}

// formatLine writes the level, the quoted message and the fields in the order they were given.
function formatLine(level: string, message: string, fields?: LogFields): string {
  let line = `level=${level} msg=${JSON.stringify(message)}`;
  if (fields === undefined) {
    return line;
  }
  for (const [key, value] of Object.entries(fields)) {
    line += ` ${key}=${formatValue(value)}`;
  }
  return line;
}

// formatValue writes a value as it is, or quoted when it holds a space, a quote, "=" or a control character.
function formatValue(value: string | number): string {
  const text = String(value);
  if (/^[^\s"=\p{Cc}]+$/u.test(text)) {
    return text;
  }
  return JSON.stringify(text);
}
