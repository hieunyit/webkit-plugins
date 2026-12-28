#!/usr/bin/env node
// Every relative link and #anchor in the tracked Markdown files must resolve. A document with a Vietnamese version
// (X.md and X.vi.md) must keep the same structure in both files and must not mix languages. No dependencies, no
// network: external URLs are not checked. Adapted from Webkit's tools/docs-check.
// Usage (repo root): node scripts/ci/docs-check.mjs
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { pathToFileURL } from 'node:url';

// Blank out fenced code blocks and HTML comments, keeping line numbers.
function prose(markdown) {
  let fence = null;
  return markdown
    .replace(/<!--[\s\S]*?-->/g, (c) => c.replace(/[^\n]/g, ' '))
    .split('\n')
    .map((line) => {
      const m = /^\s*(?:>\s*)*(`{3,}|~{3,})(.*)$/.exec(line);
      if (fence) {
        if (m && m[1][0] === fence[0] && m[1].length >= fence.length && !m[2].trim()) fence = null;
        return '';
      }
      if (m) {
        fence = m[1];
        return '';
      }
      return line;
    });
}

// GitHub's heading anchor: rendered text, lower case, punctuation dropped, spaces to hyphens.
export function slug(heading) {
  return heading
    .split(/(`[^`]*`)/)
    .map((part) =>
      part.startsWith('`')
        ? part.slice(1, -1)
        : part
            .replace(/!?\[([^\]]*)\](\([^)]*\)|\[[^\]]*\])/g, '$1')
            .replace(/<[^>]+>/g, '')
            .replace(/(^|\W)_+([^_]+)_+(?=\W|$)/g, '$1$2'),
    )
    .join('')
    .trim()
    .toLowerCase()
    .replace(/[^\p{L}\p{M}\p{N}\p{Pc} -]/gu, '')
    .replace(/ /g, '-');
}

export function anchors(markdown) {
  const seen = new Map();
  const out = new Set();
  for (const line of prose(markdown)) {
    for (const m of line.matchAll(/<a\s[^>]*?(?:id|name)="([^"]+)"/g)) out.add(m[1]);
    const h = /^ {0,3}#{1,6}\s+(.*?)(?:\s+#+)?\s*$/.exec(line);
    if (!h) continue;
    const base = slug(h[1]);
    const n = seen.get(base) ?? 0;
    seen.set(base, n + 1);
    out.add(n ? `${base}-${n}` : base);
  }
  return out;
}

// [{line, target}] of inline links and images, reference definitions and HTML href/src.
export function links(markdown) {
  const out = [];
  prose(markdown).forEach((raw, i) => {
    const line = raw.replace(/(`+)(?:(?!\1).)+?\1/g, 'code');
    const found = [
      ...line.matchAll(/\]\(\s*(<[^>]*>|(?:[^()\s]|\([^()\s]*\))+)(?:\s+(?:"[^"]*"|'[^']*'))?\s*\)/g),
      ...line.matchAll(/^ {0,3}\[[^\]^]+\]:\s+(<[^>]*>|\S+)/g),
      ...line.matchAll(/<(?:a|img)\s[^>]*?(?:href|src)="([^"]*)"/g),
    ];
    for (const m of found) out.push({ line: i + 1, target: m[1].replace(/^<|>$/g, '') });
  });
  return out;
}

const VIETNAMESE = /[àáảãạăằắẳẵặâầấẩẫậèéẻẽẹêềếểễệìíỉĩịòóỏõọôồốổỗộơờớởỡợùúủũụưừứửữựỳýỷỹỵđ]/i;
const ENGLISH = /^(a|an|and|are|as|be|by|can|does|each|for|from|has|if|in|is|it|must|not|of|on|only|or|that|the|this|to|when|with)$/i;
const words = (line) => line.match(/[\p{L}\p{M}]+/gu) ?? [];

// The Vietnamese counterpart of an English document, or undefined for a document kept in one language.
function vietnameseOf(rel, known) {
  const sibling = rel.replace(/\.md$/, '.vi.md');
  return known.has(sibling) ? sibling : undefined;
}

// Heading levels in order and the number of code blocks.
function outline(markdown) {
  const text = prose(markdown);
  const fences = markdown.split('\n').filter((line, i) => !text[i] && /^\s*(?:>\s*)*(`{3,}|~{3,})/.test(line)).length;
  return { levels: text.map((line) => /^ {0,3}(#{1,6})\s/.exec(line)?.[1].length).filter(Boolean), blocks: fences / 2 };
}

// Lines written in the other language. Inline code, link targets and quoted strings (UI labels, titles) may hold either.
export function foreignLines(markdown, language) {
  const out = [];
  prose(markdown).forEach((raw, i) => {
    const line = raw
      .replace(/(`+)(?:(?!\1).)+?\1/g, ' ')
      .replace(/\]\([^)]*\)/g, ' ')
      .replace(/"[^"]*"|“[^”]*”/g, ' ');
    const all = words(line);
    const marked = all.filter((word) => VIETNAMESE.test(word)).length;
    if (language === 'en' ? marked >= 3 : marked === 0 && all.filter((word) => ENGLISH.test(word)).length >= 2) out.push(i + 1);
  });
  return out;
}

// Problems between the two languages: a missing English page, different structure, mixed text, links that switch language.
export function languages(root, files) {
  const known = new Set(files);
  const read = (rel) => fs.readFileSync(path.join(root, rel), 'utf8');
  const problems = [];
  const pairs = files.map((en) => [en, vietnameseOf(en, known)]).filter(([, vi]) => vi);
  for (const rel of files) {
    const en = rel.replace(/\.vi\.md$/, '.md');
    if (en !== rel && !known.has(en)) problems.push(`${rel}: no English version (${en})`);
  }
  const other = { en: new Set(pairs.map(([, vi]) => vi)), vi: new Set(pairs.map(([en]) => en)) };
  for (const [en, vi] of pairs) {
    const [a, b] = [outline(read(en)), outline(read(vi))];
    if (a.levels.join() !== b.levels.join()) {
      const at = a.levels.findIndex((level, i) => level !== b.levels[i]);
      problems.push(`${vi}: headings differ from ${en} (${a.levels.length} and ${b.levels.length}), from heading ${(at < 0 ? a.levels.length : at) + 1}`);
    }
    if (a.blocks !== b.blocks) problems.push(`${vi}: ${b.blocks} code block(s), ${en} has ${a.blocks}`);
    for (const [rel, language] of [[en, 'en'], [vi, 'vi']]) {
      for (const line of foreignLines(read(rel), language)) {
        problems.push(`${rel}:${line}: ${language === 'en' ? 'Vietnamese text in the English version' : 'not translated into Vietnamese'}`);
      }
      const counterpart = language === 'en' ? vi : en;
      for (const { line, target } of links(read(rel))) {
        if (!target || /^([a-z][a-z0-9+.-]*:|\/\/|#)/i.test(target)) continue;
        const to = path.posix.join(path.posix.dirname(rel), decodeURI(target.split('#')[0]));
        if (to !== counterpart && other[language].has(to)) problems.push(`${rel}:${line}: links to the other language: ${target}`);
      }
    }
  }
  return problems;
}

export function check(root, files) {
  const cache = new Map();
  const anchorsOf = (file) => {
    if (!cache.has(file)) cache.set(file, anchors(fs.readFileSync(file, 'utf8')));
    return cache.get(file);
  };
  const problems = [];
  for (const rel of files) {
    const file = path.join(root, rel);
    const markdown = fs.readFileSync(file, 'utf8');
    for (const { line, target } of links(markdown)) {
      if (!target || /^([a-z][a-z0-9+.-]*:|\/\/)/i.test(target)) continue;
      const hash = target.indexOf('#');
      let to = hash < 0 ? target : target.slice(0, hash);
      let frag = hash < 0 ? '' : target.slice(hash + 1);
      try {
        to = decodeURIComponent(to.split('?')[0]);
        frag = decodeURIComponent(frag);
      } catch {
        problems.push(`${rel}:${line}: malformed escape in ${target}`);
        continue;
      }
      let dest = !to ? file : to.startsWith('/') ? path.join(root, to) : path.resolve(path.dirname(file), to);
      if (path.relative(root, dest).startsWith('..') || !fs.existsSync(dest)) {
        problems.push(`${rel}:${line}: missing file: ${target}`);
        continue;
      }
      if (!frag) continue;
      if (fs.statSync(dest).isDirectory()) dest = path.join(dest, 'README.md');
      if (dest.endsWith('.md') && fs.existsSync(dest) && !anchorsOf(dest).has(frag)) {
        problems.push(`${rel}:${line}: missing anchor: ${target}`);
      }
    }
  }
  return problems;
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const files = execFileSync('git', ['ls-files', '-z', '*.md'], { encoding: 'utf8' })
    .split('\0')
    .filter((f) => f && fs.existsSync(f));
  const problems = [...check(process.cwd(), files), ...languages(process.cwd(), files)];
  for (const p of problems) console.error(p);
  console.log(`docs-check: ${files.length} file(s), ${problems.length} problem(s)`);
  process.exit(problems.length ? 1 : 0);
}
