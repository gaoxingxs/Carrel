// A little Markdown, as agents write it, built as DOM nodes: the text never
// becomes HTML. Fenced code, headings, lists, tables, paragraphs; inline code and
// bold. Links show as their text.
import { el } from "./dom.js";

const INLINE = /(`[^`\n]+`|\*\*[^*\n]+\*\*|\[[^\]\n]+\]\([^)\s]+\))/g;

function inline(parent, text) {
  let at = 0;
  for (const m of text.matchAll(INLINE)) {
    if (m.index > at) parent.append(text.slice(at, m.index));
    const t = m[0];
    if (t.startsWith("`")) parent.append(el("code", "", t.slice(1, -1)));
    else if (t.startsWith("**")) parent.append(el("strong", "", t.slice(2, -2)));
    else parent.append(t.slice(1, t.indexOf("](")));
    at = m.index + t.length;
  }
  if (at < text.length) parent.append(text.slice(at));
}

function tableCells(line) {
  // An escaped pipe belongs to the cell, including inside inline code.
  const cells = [];
  let cell = "", escaped = false;
  for (const ch of line.trim()) {
    if (ch === "|" && !escaped) {
      cells.push(cell.trim());
      cell = "";
    } else if (ch === "|") cell = cell.slice(0, -1) + ch;
    else cell += ch;
    escaped = ch === "\\" && !escaped;
  }
  if (!cells.length) return null;
  cells.push(cell.trim());
  if (line.trimStart().startsWith("|")) cells.shift();
  if (cell === "") cells.pop();
  return cells;
}

function tableRow(section, tag, values, rules) {
  const tr = section.insertRow();
  values.slice(0, rules.length).forEach((value, col) => {
    const cell = el(tag);
    if (tag === "th") cell.scope = "col";
    const rule = rules[col];
    if (rule.endsWith(":")) cell.style.textAlign = rule.startsWith(":") ? "center" : "right";
    inline(cell, value);
    tr.append(cell);
  });
  // A sparse row in a wide table only needs one empty DOM node.
  if (values.length < rules.length) tr.insertCell().colSpan = rules.length - values.length;
}

export function markdown(text) {
  const out = document.createDocumentFragment();
  const lines = text.replace(/\r\n/g, "\n").split("\n");
  let para = null;
  let list = null;
  const end = () => {
    para = null;
    list = null;
  };
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    const fence = line.match(/^\s*```/);
    if (fence) {
      end();
      const code = [];
      for (i++; i < lines.length && !/^\s*```/.test(lines[i]); i++) code.push(lines[i]);
      out.append(el("pre", "code", code.join("\n")));
      continue;
    }
    if (!line.trim()) {
      end();
      continue;
    }
    const next = lines[i + 1];
    if (line.includes("|") && next && /^[\s:|-]+$/.test(next)) {
      const header = tableCells(line);
      const rules = tableCells(next);
      if (header?.length && header.length === rules?.length && rules.every(r => /^:?-+:?$/.test(r))) {
        end();
        const wrap = el("div", "md-table");
        const table = el("table");
        tableRow(table.createTHead(), "th", header, rules);
        const body = table.createTBody();
        i++;
        while (i + 1 < lines.length && !/^\s*(?:`{3}|#{1,6}\s|(?:[-*+]|\d+[.)])\s)/.test(lines[i + 1])) {
          const values = tableCells(lines[i + 1]);
          if (!values) break;
          tableRow(body, "td", values, rules);
          i++;
        }
        wrap.append(table);
        out.append(wrap);
        continue;
      }
    }
    const h = line.match(/^(#{1,6})\s+(.*)$/);
    if (h) {
      end();
      const e = el("div", "h");
      inline(e, h[2]);
      out.append(e);
      continue;
    }
    const li = line.match(/^\s*(?:[-*+]|(\d+)[.)])\s+(.*)$/);
    if (li) {
      para = null;
      const ordered = li[1] != null;
      if (!list || list.ordered !== ordered) {
        list = { ordered, node: el(ordered ? "ol" : "ul") };
        if (ordered) list.node.start = Number(li[1]);
        out.append(list.node);
      }
      const item = el("li");
      inline(item, li[2]);
      list.node.append(item);
      continue;
    }
    list = null;
    if (!para) {
      para = el("p");
      out.append(para);
    } else {
      para.append(el("br"));
    }
    inline(para, line);
  }
  return out;
}
