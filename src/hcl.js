import path from "node:path";
import {
  fileExists,
  normalizePath,
  readJSON,
  readText,
  relativePath,
  walkFiles,
} from "./files.js";

export const parseHCLRoot = (root) => {
  const absoluteRoot = path.resolve(root);
  const files = walkFiles(absoluteRoot).filter(
    (filePath) => filePath.endsWith(".tf") || filePath.endsWith(".tf.json"),
  );

  const model = emptyHCLModel();
  for (const filePath of files) {
    const relativeFile = relativePath(absoluteRoot, filePath);
    const parsed = filePath.endsWith(".tf.json")
      ? parseTerraformJSONFile(filePath, relativeFile)
      : parseHCLFile(filePath, relativeFile);
    mergeHCLModel(model, parsed);
  }
  return model;
};

export const parseHCLFile = (filePath, relativeFile = filePath) => {
  const source = readText(filePath);
  return parseHCLText(source, relativeFile);
};

export const parseHCLText = (source, relativeFile = "<memory>") => {
  const model = emptyHCLModel();
  const blocks = extractBlocks(source);

  for (const block of blocks) {
    if (block.type === "resource" && block.labels.length >= 2) {
      const [type, name] = block.labels;
      const attributes = topLevelAssignments(block.body);
      model.resources.push({
        address: `${type}.${name}`,
        mode: "managed",
        type,
        name,
        file: relativeFile,
        line: block.line,
        attributes: Object.keys(attributes),
        attributeLines: attributeLines(attributes, block.line),
        references: extractReferences(block.body),
      });
      continue;
    }

    if (block.type === "data" && block.labels.length >= 2) {
      const [type, name] = block.labels;
      const attributes = topLevelAssignments(block.body);
      model.dataSources.push({
        address: `data.${type}.${name}`,
        mode: "data",
        type,
        name,
        file: relativeFile,
        line: block.line,
        attributes: Object.keys(attributes),
        attributeLines: attributeLines(attributes, block.line),
        references: extractReferences(block.body),
      });
      continue;
    }

    if (block.type === "module" && block.labels.length >= 1) {
      const [name] = block.labels;
      const attributes = topLevelAssignments(block.body);
      model.modules.push({
        address: `module.${name}`,
        name,
        source: literalString(attributes.source?.value),
        version: literalString(attributes.version?.value),
        ref: refFromSource(literalString(attributes.source?.value)),
        file: relativeFile,
        line: block.line,
        arguments: Object.keys(attributes).filter((key) => key !== "source"),
        argumentLines: attributeLines(attributes, block.line),
        references: extractReferences(block.body),
      });
      continue;
    }

    if (block.type === "variable" && block.labels.length >= 1) {
      const [name] = block.labels;
      const attributes = topLevelAssignments(block.body);
      model.variables[name] = {
        name,
        file: relativeFile,
        line: block.line,
        type: attributes.type?.value?.trim(),
        hasDefault: attributes.default !== undefined,
        defaultSource: attributes.default?.value?.trim(),
        required: attributes.default === undefined,
        nullable: parseBoolean(attributes.nullable?.value, true),
        sensitive: parseBoolean(attributes.sensitive?.value, false),
        deprecated: literalString(attributes.deprecated?.value),
        validations: extractValidationBlocks(block.body),
      };
      continue;
    }

    if (block.type === "output" && block.labels.length >= 1) {
      const [name] = block.labels;
      const attributes = topLevelAssignments(block.body);
      model.outputs[name] = {
        name,
        file: relativeFile,
        line: block.line,
        valueSource: attributes.value?.value?.trim(),
        sensitive: parseBoolean(attributes.sensitive?.value, false),
        references: extractReferences(attributes.value?.value ?? block.body),
      };
      continue;
    }

    if (block.type === "terraform") {
      const attributes = topLevelAssignments(block.body);
      if (attributes.required_version) {
        model.requiredVersion = literalString(attributes.required_version.value);
      }
      Object.assign(
        model.requiredProviders,
        parseRequiredProviders(block.body, relativeFile, block.line),
      );
    }
  }

  return model;
};

export const extractBlocks = (source) => {
  const blocks = [];
  const headerPattern =
    /(?:^|\n)([ \t]*)([A-Za-z_][A-Za-z0-9_-]*)\s*((?:"[^"]+"\s*)*)\{/g;
  let match;

  while ((match = headerPattern.exec(source)) !== null) {
    const braceIndex = headerPattern.lastIndex - 1;
    const closeIndex = findMatchingBrace(source, braceIndex);
    if (closeIndex === -1) continue;

    const type = match[2];
    const labels = [...match[3].matchAll(/"([^"]+)"/g)].map((item) => item[1]);
    const line = lineNumber(source, match.index + (match[0][0] === "\n" ? 1 : 0));
    blocks.push({
      type,
      labels,
      body: source.slice(braceIndex + 1, closeIndex),
      start: match.index,
      open: braceIndex,
      close: closeIndex,
      line,
    });

    headerPattern.lastIndex = closeIndex + 1;
  }

  return blocks;
};

export const topLevelAssignments = (body) => {
  const assignments = {};
  const lines = body.split(/\r?\n/);
  let depth = 0;

  for (let index = 0; index < lines.length; index += 1) {
    const line = lines[index];
    const trimmed = line.trim();
    if (depth === 0) {
      const match = trimmed.match(/^([A-Za-z_][A-Za-z0-9_-]*)\s*=\s*(.*)$/);
      if (match) {
        assignments[match[1]] = {
          value: collectAssignmentValue(lines, index, match[2]),
          lineOffset: index + 1,
        };
      }
    }
    depth += braceDelta(line);
    if (depth < 0) depth = 0;
  }

  return assignments;
};

export const extractReferences = (source) => {
  const references = new Set();
  if (!source) return [];

  const patterns = [
    /\b(module\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+)\b/g,
    /\b(var\.[A-Za-z0-9_-]+)\b/g,
    /\b(local\.[A-Za-z0-9_-]+)\b/g,
    /\b(data\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+)\b/g,
    /\b([A-Za-z0-9_]+_[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+)\b/g,
  ];

  for (const pattern of patterns) {
    for (const match of source.matchAll(pattern)) {
      references.add(match[1]);
    }
  }

  return [...references].sort();
};

export const buildReferenceIndex = (model) => {
  const resourcesByType = new Map();
  const dataSourcesByType = new Map();
  const moduleOutputReferences = new Map();

  for (const resource of model.resources) {
    appendMap(resourcesByType, resource.type, resource);
  }

  for (const dataSource of model.dataSources) {
    appendMap(dataSourcesByType, dataSource.type, dataSource);
  }

  const allBlocks = [
    ...model.resources,
    ...model.dataSources,
    ...model.modules,
    ...Object.values(model.outputs),
  ];

  for (const block of allBlocks) {
    for (const reference of block.references ?? []) {
      const match = reference.match(/^module\.([A-Za-z0-9_-]+)\.([A-Za-z0-9_-]+)$/);
      if (!match) continue;
      appendMap(moduleOutputReferences, `${match[1]}.${match[2]}`, {
        file: block.file,
        line: block.line,
        reference,
      });
    }
  }

  return {
    resourcesByType,
    dataSourcesByType,
    moduleOutputReferences,
  };
};

export const parseRequiredProviders = (terraformBody, file, baseLine) => {
  const result = {};
  const requiredProviders = extractBlocks(terraformBody).find(
    (block) => block.type === "required_providers",
  );
  if (!requiredProviders) return result;

  const assignments = topLevelAssignments(requiredProviders.body);
  for (const [name, assignment] of Object.entries(assignments)) {
    const value = assignment.value.trim();
    const source = value.match(/\bsource\s*=\s*"([^"]+)"/)?.[1];
    const version = value.match(/\bversion\s*=\s*"([^"]+)"/)?.[1];
    const directVersion = value.match(/^"([^"]+)"/)?.[1];
    result[name] = {
      name,
      source: normalizeProviderSource(source ?? name),
      versionConstraint: version ?? directVersion,
      file,
      line: baseLine + assignment.lineOffset,
    };
  }
  return result;
};

export const normalizeProviderSource = (source) => {
  if (!source) return source;
  if (source.startsWith("registry.terraform.io/")) return source;
  const parts = source.split("/");
  if (parts.length === 2) return `registry.terraform.io/${source}`;
  return source;
};

const parseTerraformJSONFile = (filePath, relativeFile) => {
  if (!fileExists(filePath)) return emptyHCLModel();
  const json = readJSON(filePath);
  const model = emptyHCLModel();

  for (const [type, resources] of Object.entries(json.resource ?? {})) {
    for (const [name, attributes] of Object.entries(resources ?? {})) {
      model.resources.push({
        address: `${type}.${name}`,
        mode: "managed",
        type,
        name,
        file: relativeFile,
        line: 1,
        attributes: Object.keys(attributes ?? {}),
        attributeLines: {},
        references: extractReferences(JSON.stringify(attributes ?? {})),
        json: true,
      });
    }
  }

  for (const [type, dataSources] of Object.entries(json.data ?? {})) {
    for (const [name, attributes] of Object.entries(dataSources ?? {})) {
      model.dataSources.push({
        address: `data.${type}.${name}`,
        mode: "data",
        type,
        name,
        file: relativeFile,
        line: 1,
        attributes: Object.keys(attributes ?? {}),
        attributeLines: {},
        references: extractReferences(JSON.stringify(attributes ?? {})),
        json: true,
      });
    }
  }

  for (const [name, attributes] of Object.entries(json.module ?? {})) {
    model.modules.push({
      address: `module.${name}`,
      name,
      source: attributes.source,
      version: attributes.version,
      ref: refFromSource(attributes.source),
      file: relativeFile,
      line: 1,
      arguments: Object.keys(attributes ?? {}).filter((key) => key !== "source"),
      argumentLines: {},
      references: extractReferences(JSON.stringify(attributes ?? {})),
      json: true,
    });
  }

  for (const [name, attributes] of Object.entries(json.variable ?? {})) {
    model.variables[name] = {
      name,
      file: relativeFile,
      line: 1,
      type: jsonExpressionSource(attributes.type),
      hasDefault: Object.hasOwn(attributes, "default"),
      defaultSource: jsonExpressionSource(attributes.default),
      required: !Object.hasOwn(attributes, "default"),
      nullable: attributes.nullable ?? true,
      sensitive: attributes.sensitive ?? false,
      deprecated: attributes.deprecated,
      validations: normalizeJSONValidations(attributes.validation),
      json: true,
    };
  }

  for (const [name, attributes] of Object.entries(json.output ?? {})) {
    model.outputs[name] = {
      name,
      file: relativeFile,
      line: 1,
      valueSource: jsonExpressionSource(attributes.value),
      sensitive: attributes.sensitive ?? false,
      references: extractReferences(JSON.stringify(attributes.value ?? attributes ?? {})),
      json: true,
    };
  }

  const terraform = json.terraform ?? {};
  if (terraform.required_version) {
    model.requiredVersion = String(terraform.required_version);
  }
  Object.assign(
    model.requiredProviders,
    parseJSONRequiredProviders(terraform.required_providers ?? {}, relativeFile),
  );

  return model;
};

const parseJSONRequiredProviders = (requiredProviders, file) =>
  Object.fromEntries(
    Object.entries(requiredProviders).map(([name, value]) => {
      const source = typeof value === "string" ? name : value.source ?? name;
      const versionConstraint = typeof value === "string" ? value : value.version;
      return [
        name,
        {
          name,
          source: normalizeProviderSource(source),
          versionConstraint,
          file,
          line: 1,
          json: true,
        },
      ];
    }),
  );

const normalizeJSONValidations = (validation) => {
  const validations = Array.isArray(validation) ? validation : validation ? [validation] : [];
  return validations.map((item) => ({
    condition_source: jsonExpressionSource(item.condition),
    error_message: item.error_message,
  }));
};

const jsonExpressionSource = (value) => {
  if (value === undefined) return undefined;
  return typeof value === "string" ? value : JSON.stringify(value);
};

const emptyHCLModel = () => ({
  resources: [],
  dataSources: [],
  modules: [],
  variables: {},
  outputs: {},
  requiredProviders: {},
  requiredVersion: undefined,
});

const mergeHCLModel = (target, source) => {
  target.resources.push(...source.resources);
  target.dataSources.push(...source.dataSources);
  target.modules.push(...source.modules);
  Object.assign(target.variables, source.variables);
  Object.assign(target.outputs, source.outputs);
  Object.assign(target.requiredProviders, source.requiredProviders);
  if (source.requiredVersion) target.requiredVersion = source.requiredVersion;
};

const findMatchingBrace = (source, openIndex) => {
  let depth = 0;
  let quote = null;
  let lineComment = false;
  let blockComment = false;

  for (let index = openIndex; index < source.length; index += 1) {
    const character = source[index];
    const next = source[index + 1];

    if (lineComment) {
      if (character === "\n") lineComment = false;
      continue;
    }

    if (blockComment) {
      if (character === "*" && next === "/") {
        blockComment = false;
        index += 1;
      }
      continue;
    }

    if (quote) {
      if (character === quote && source[index - 1] !== "\\") quote = null;
      continue;
    }

    if (character === "/" && next === "/") {
      lineComment = true;
      index += 1;
      continue;
    }
    if (character === "#") {
      lineComment = true;
      continue;
    }
    if (character === "/" && next === "*") {
      blockComment = true;
      index += 1;
      continue;
    }
    if (character === '"' || character === "'") {
      quote = character;
      continue;
    }
    if (character === "{") depth += 1;
    if (character === "}") {
      depth -= 1;
      if (depth === 0) return index;
    }
  }

  return -1;
};

const collectAssignmentValue = (lines, startIndex, firstLineValue) => {
  const values = [firstLineValue];
  let depth = braceDelta(firstLineValue);
  for (let index = startIndex + 1; index < lines.length && depth > 0; index += 1) {
    values.push(lines[index]);
    depth += braceDelta(lines[index]);
  }
  return values.join("\n");
};

const braceDelta = (line) => {
  let delta = 0;
  let quote = null;
  for (let index = 0; index < line.length; index += 1) {
    const character = line[index];
    if ((character === '"' || character === "'") && line[index - 1] !== "\\") {
      quote = quote === character ? null : quote ?? character;
      continue;
    }
    if (quote) continue;
    if (character === "{" || character === "[" || character === "(") delta += 1;
    if (character === "}" || character === "]" || character === ")") delta -= 1;
  }
  return delta;
};

const literalString = (source) => {
  if (!source) return undefined;
  return source.match(/^\s*"([^"]*)"/)?.[1];
};

const parseBoolean = (source, fallback) => {
  if (!source) return fallback;
  const normalized = source.trim();
  if (normalized === "true") return true;
  if (normalized === "false") return false;
  return fallback;
};

const refFromSource = (source) => {
  if (!source) return undefined;
  return new URLSearchParams(source.split("?")[1] ?? "").get("ref") ?? undefined;
};

const attributeLines = (assignments, baseLine) =>
  Object.fromEntries(
    Object.entries(assignments).map(([name, assignment]) => [
      name,
      baseLine + assignment.lineOffset,
    ]),
  );

const extractValidationBlocks = (body) =>
  extractBlocks(body)
    .filter((block) => block.type === "validation")
    .map((block) => {
      const assignments = topLevelAssignments(block.body);
      return {
        condition_source: assignments.condition?.value?.trim(),
        error_message: literalString(assignments.error_message?.value),
      };
    });

const lineNumber = (source, index) => source.slice(0, index).split(/\r?\n/).length;

const appendMap = (map, key, value) => {
  const values = map.get(key) ?? [];
  values.push(value);
  map.set(key, values);
};
