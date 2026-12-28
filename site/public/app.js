const byId = (id) => document.getElementById(id);

const tabs = [...document.querySelectorAll('[role="tab"]')];
const select = (tab) => {
  for (const t of tabs) {
    const on = t === tab;
    t.setAttribute("aria-selected", String(on));
    t.tabIndex = on ? 0 : -1;
    byId(t.getAttribute("aria-controls")).hidden = !on;
  }
};
tabs.forEach((tab, i) => {
  tab.addEventListener("click", () => select(tab));
  tab.addEventListener("keydown", (e) => {
    const step = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
    if (!step) return;
    e.preventDefault();
    const next = tabs[(i + step + tabs.length) % tabs.length];
    select(next);
    next.focus();
  });
});

const receipts = [...document.querySelectorAll("[data-r]")];
let current = receipts.findIndex((r) => !r.hidden);
const turn = (step) => {
  current = (current + step + receipts.length) % receipts.length;
  receipts.forEach((r, i) => (r.hidden = i !== current));
  byId("count").textContent = `Request ${current + 1} of ${receipts.length}`;
};
byId("prev").addEventListener("click", () => turn(-1));
byId("next").addEventListener("click", () => turn(1));

const taken = new Set(
  `alias bash bg break builtin case cat cd chmod chown cmd command continue coproc cp curl declare dir disown
  do docker done echo elif else enable esac eval exec exit export false fg fi for function gh git hash help
  history if in jobs kill let local logout ls mkdir mv node npm npx popd powershell printf ps pushd pwd pwsh
  python python3 read readonly return rm select set sh shift source ssh sudo test then time times trap true
  type typeset ulimit umask unalias unset until wait wget where which while zsh
  claude codex copilot droid jan omp opencode pi`.split(/\s+/),
);
const problem = (name) => {
  if (!name || name === "tokevo") return "";
  if (!/^[a-z][a-z0-9-]{0,22}[a-z0-9]$/.test(name)) return "Use 2 to 24 letters, digits or dashes, starting with a letter.";
  if (name.startsWith("tokevo-")) return "Names that start with tokevo- are used by Tokevo itself.";
  return taken.has(name) ? `${name} is already the name of another command.` : "";
};

const tools = [...byId("chips").children];
const field = byId("name");
const hint = byId("hint");
const advice = hint.textContent;
let tool = tools[0].dataset.command;
const showCommand = () => {
  const typed = field.value.trim().toLowerCase();
  const error = problem(typed);
  const name = typed && !error ? typed : "tokevo";
  hint.textContent = error || advice;
  hint.classList.toggle("err", Boolean(error));
  field.setAttribute("aria-invalid", String(Boolean(error)));
  byId("cn").textContent = name;
  byId("ct").textContent = tool;
  byId("also").textContent = name === "tokevo" ? "The command everyone starts with." : `tokevo launch ${tool} keeps working too.`;
};
for (const button of tools) {
  button.addEventListener("click", () => {
    tool = button.dataset.command;
    for (const b of tools) b.setAttribute("aria-pressed", String(b === button));
    showCommand();
  });
}
field.addEventListener("input", showCommand);
showCommand();

const copy = byId("copy");
const copyLabel = copy.textContent;
copy.addEventListener("click", async () => {
  try {
    await navigator.clipboard.writeText(byId("cmd").textContent);
    copy.textContent = "Copied";
  } catch {
    copy.textContent = "Select the text to copy it";
  }
  setTimeout(() => (copy.textContent = copyLabel), 2000);
});
