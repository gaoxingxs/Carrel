// A little Markdown, as agents write it, built as DOM nodes: the text never
// becomes HTML. Fenced code, headings, lists, paragraphs; inline code and
// bold. Links show as their text.

function el(tag, cls, text) {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text != null) e.textContent = text;
  return e;
}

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
