// Browser regression fixture. Import from terminal.html?chat=1 in a touch viewport.
export async function checkMobileInput({ detail, messages }) {
  const equal = (value, want) => {
    if (JSON.stringify(value) !== JSON.stringify(want)) throw Error(JSON.stringify({ value, want }));
  };
  const input = (type, inputType, extra = {}) => new InputEvent(type, {
    inputType, bubbles: true, composed: true, cancelable: type === "beforeinput", ...extra,
  });
  const key = (type, name, code, extra = {}) => new KeyboardEvent(type, {
    key: name, keyCode: code, bubbles: true, cancelable: true, ...extra,
  });

  const table = "| Name | Value | Alignment |\n| :-- | :--: | --: |\n| **bold** | a\\|b | 2 |\n| short |\n";
  detail.onMessage({ t: "chat", reset: true, entries: [{ kind: "agent", text: table +
    "- a list | with a pipe\n\n" + "\x60\x60\x60\n" + table + "\x60\x60\x60" }] });
  await new Promise(requestAnimationFrame);
  const row = detail.chatEl.querySelector("tbody tr");
  equal([...row.cells].map(c => c.textContent), ["bold", "a|b", "2"]);
  equal(row.cells[2].style.textAlign, "right");
  equal(!!row.querySelector("strong"), true);
  equal(row.nextElementSibling.cells[1].colSpan, 2);
  equal(detail.chatEl.querySelectorAll("table").length, 1);
  equal(detail.chatEl.querySelector("li").textContent, "a list | with a pipe");
  const { markdown } = await import("../web/md.js");
  const wide = document.createElement("div");
  const columns = Array(12).fill("name").join("|");
  wide.append(markdown(columns + "\n" + Array(12).fill("---").join("|") + "\n" + columns));
  detail.chatEl.append(wide);
  const scroller = wide.querySelector(".md-table");
  equal(scroller.scrollWidth > scroller.clientWidth, true);
  equal(detail.chatEl.scrollWidth, detail.chatEl.clientWidth);

  const field = detail.input;
  const draft = text => { field.value = text; field.dispatchEvent(input("input", "insertFromPaste")); };
  const submits = () => messages.filter(m => m.t === "submit");
  const sendCase = (text, action) => {
    draft(text);
    const before = submits().length;
    action();
    equal(submits().slice(before).map(m => m.data), [text]);
    detail.onMessage({ t: "submission", token: detail.draft.pending.token, state: "sent" });
    equal(field.value, "");
  };
  sendCase("button\nmultiline", () => detail.sendButton.click());
  sendCase("enter", () => {
    equal(field.dispatchEvent(key("keydown", "Enter", 13)), false);
    field.dispatchEvent(key("keyup", "Enter", 13));
  });
  sendCase("soft send", () => equal(field.dispatchEvent(input("beforeinput", "insertParagraph")), false));
  sendCase("input-only", () => {
    field.value += "\n";
    field.dispatchEvent(input("input", "insertLineBreak"));
  });
  const before = submits().length;
  draft("line");
  equal(field.dispatchEvent(key("keydown", "Enter", 13, { shiftKey: true })), true);
  equal(field.dispatchEvent(input("beforeinput", "insertLineBreak")), true);
  field.value += "\n";
  field.dispatchEvent(input("input", "insertLineBreak"));
  field.dispatchEvent(key("keyup", "Enter", 13));
  equal(detail.draft.text, "line\n");
  field.dispatchEvent(new CompositionEvent("compositionstart"));
  equal(field.dispatchEvent(key("keydown", "Enter", 229, { isComposing: true })), true);
  field.dispatchEvent(new CompositionEvent("compositionend", { data: "好" }));
  field.dispatchEvent(key("keyup", "Enter", 13));
  equal(submits().length, before);

  detail.show("term");
  detail.resizable = true;
  await detail.startTerm(80, 24);
  const term = detail.term.textarea;
  const edit = (inputType, value, extra = {}) => {
    if (term.dispatchEvent(input("beforeinput", inputType, extra))) {
      term.value = value;
      term.dispatchEvent(input("input", inputType, extra));
    }
  };
  edit("insertText", "old", { data: "old" });
  term.dispatchEvent(key("keydown", "Unidentified", 229));
  edit("deleteContentBackward", "ol");
  term.dispatchEvent(key("keyup", "Unidentified", 229));
  term.dispatchEvent(key("keydown", "Unidentified", 229));
  edit("insertText", "olx", { data: "x" });
  term.dispatchEvent(key("keyup", "Unidentified", 229));
  term.value = "ol"; // Keyboard supplies only the post-edit event.
  term.dispatchEvent(input("input", "deleteContentBackward"));
  term.dispatchEvent(key("keydown", "Backspace", 8));
  term.dispatchEvent(key("keyup", "Backspace", 8));
  term.value = "";
  edit("deleteContentBackward", ""); // Also delete text already in the CLI editor.
  term.dispatchEvent(new CompositionEvent("compositionstart", { bubbles: true }));
  edit("insertCompositionText", "好", { data: "好", isComposing: true });
  term.dispatchEvent(new CompositionEvent("compositionend", { data: "好", bubbles: true }));
  await new Promise(resolve => setTimeout(resolve, 20));
  edit("insertLineBreak", "好\n");
  equal(messages.filter(m => m.t === "input").map(m => m.data), ["old", "\x7f", "x", "\x7f", "\x7f", "\x7f", "好", "\r"]);
  return "Markdown tables, button/keyboard submission, multiline drafts, IME and terminal input bytes passed";
}
