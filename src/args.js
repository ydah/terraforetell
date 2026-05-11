export const parseArgs = (argv) => {
  const parsed = { _: [] };

  for (let index = 0; index < argv.length; index += 1) {
    const token = argv[index];

    if (token === "--") {
      parsed._.push(...argv.slice(index + 1));
      break;
    }

    if (!token.startsWith("-") || token === "-") {
      parsed._.push(token);
      continue;
    }

    if (token.startsWith("--no-")) {
      setValue(parsed, toCamelCase(token.slice(5)), false);
      continue;
    }

    const [rawName, inlineValue] = token.slice(2).split(/=(.*)/s, 2);
    const name = toCamelCase(rawName);

    if (inlineValue !== undefined) {
      setValue(parsed, name, coerce(inlineValue));
      continue;
    }

    const next = argv[index + 1];
    if (next !== undefined && !next.startsWith("-")) {
      index += 1;
      setValue(parsed, name, coerce(next));
      continue;
    }

    setValue(parsed, name, true);
  }

  return parsed;
};

export const optionList = (value, fallback = []) => {
  if (value === undefined || value === null || value === false) return fallback;
  const values = Array.isArray(value) ? value : String(value).split(",");
  return values.map((item) => String(item).trim()).filter(Boolean);
};

export const optionArray = (value) => {
  if (value === undefined || value === null || value === false) return [];
  return Array.isArray(value) ? value : [value];
};

const setValue = (target, key, value) => {
  if (target[key] === undefined) {
    target[key] = value;
    return;
  }

  if (Array.isArray(target[key])) {
    target[key].push(value);
    return;
  }

  target[key] = [target[key], value];
};

const coerce = (value) => {
  if (value === "true") return true;
  if (value === "false") return false;
  return value;
};

const toCamelCase = (value) =>
  value.replace(/-([a-z])/g, (_, character) => character.toUpperCase());
