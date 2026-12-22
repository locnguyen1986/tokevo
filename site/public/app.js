document.documentElement.classList.add("js");
const reduced = matchMedia("(prefers-reduced-motion: reduce)").matches;

// Tabs: arrow keys move between them.
for (const list of document.querySelectorAll('[role="tablist"]')) {
  const tabs = [...list.children];
  const select = (tab) => {
    for (const t of tabs) {
      const on = t === tab;
      t.setAttribute("aria-selected", String(on));
      t.tabIndex = on ? 0 : -1;
      document.getElementById(t.getAttribute("aria-controls")).hidden = !on;
    }
  };
  list.addEventListener("click", (e) => {
    const tab = e.target.closest('[role="tab"]');
    if (tab) select(tab);
  });
  list.addEventListener("keydown", (e) => {
    const step = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
    if (!step) return;
    e.preventDefault();
    const next = tabs[(tabs.indexOf(document.activeElement) + step + tabs.length) % tabs.length];
    select(next);
    next.focus();
  });
}

// People: selecting one opens their week and closes the others.
const people = [...document.querySelectorAll(".who-btn")];
for (const button of people) {
  button.addEventListener("click", () => {
    const open = button.getAttribute("aria-expanded") !== "true";
    for (const b of people) {
      const on = open && b === button;
      b.setAttribute("aria-expanded", String(on));
      document.getElementById(b.getAttribute("aria-controls")).hidden = !on;
    }
  });
}

// Requests: the selection moves by itself until someone picks a row or pauses motion.
const rows = [...document.querySelectorAll("[data-i]")];
const pause = document.getElementById("pause");
let current = 0;
let picked = reduced;
const show = (i) => {
  current = i;
  rows.forEach((row, k) => {
    row.classList.toggle("sel", k === i);
    row.querySelector("button").setAttribute("aria-pressed", String(k === i));
  });
  for (const r of document.querySelectorAll("[data-r]")) r.hidden = Number(r.dataset.r) !== i;
};
rows.forEach((row, i) =>
  row.addEventListener("click", () => {
    picked = true;
    show(i);
  }),
);
document.querySelector(".ledger").addEventListener("focusin", () => (picked = true));
setInterval(() => {
  if (!picked && !pause.checked && !document.hidden) show((current + 1) % rows.length);
}, 3500);

// The flow diagram keeps moving, so it can be paused.
pause.addEventListener("change", () => {
  for (const svg of document.querySelectorAll(".flow")) {
    if (pause.checked) svg.pauseAnimations();
    else svg.unpauseAnimations();
  }
});

// Charts draw once, when they scroll into view.
const seen = new IntersectionObserver(
  (entries) => {
    for (const e of entries) {
      if (!e.isIntersecting) continue;
      e.target.classList.add("in");
      seen.unobserve(e.target);
    }
  },
  { threshold: 0.2 },
);
for (const el of document.querySelectorAll(".reveal")) seen.observe(el);

const place = (plot, tip, x, text) => {
  tip.textContent = text;
  tip.hidden = false;
  const left = Math.max(0, Math.min(x + 12, plot.clientWidth - tip.offsetWidth));
  tip.style.left = `${left}px`;
};

// Line chart: crosshair and values for the nearest day.
const figure = document.querySelector("[data-line]");
{
  const { a, b } = JSON.parse(figure.dataset.line);
  const plot = figure.querySelector(".plot");
  const svg = plot.querySelector("svg");
  const tip = plot.querySelector(".tip");
  const cross = svg.querySelector(".cross");
  const y = (v) => 236 - (v / 7000) * 214;
  const usd = (v) => `$${v.toLocaleString("en-US")}`;
  svg.addEventListener("pointermove", (e) => {
    const box = svg.getBoundingClientRect();
    const x = ((e.clientX - box.left) / box.width) * 560;
    const day = Math.max(1, Math.min(30, Math.round((x - 44) / (500 / 30))));
    const px = 44 + day * (500 / 30);
    cross.setAttribute("visibility", "visible");
    cross.setAttribute("transform", `translate(${px} 0)`);
    cross.querySelector(".ca").setAttribute("cy", y(a[day]));
    cross.querySelector(".cb").setAttribute("cy", y(b[day]));
    place(plot, tip, (px / 560) * box.width, `Day ${day}\nAutomatic ${usd(a[day])}\nStrongest tier ${usd(b[day])}`);
  });
  svg.addEventListener("pointerleave", () => {
    cross.setAttribute("visibility", "hidden");
    tip.hidden = true;
  });
}

for (const bar of document.querySelectorAll("[data-tip]")) {
  const plot = bar.closest(".plot");
  const tip = plot.querySelector(".tip");
  bar.addEventListener("pointerenter", () => {
    const x = bar.getBoundingClientRect().right - plot.getBoundingClientRect().left;
    place(plot, tip, x, bar.dataset.tip.replaceAll("|", "\n"));
  });
  bar.addEventListener("pointerleave", () => (tip.hidden = true));
}

for (const link of document.querySelectorAll(".menu a")) {
  link.addEventListener("click", () => (link.closest("details").open = false));
}

for (const button of document.querySelectorAll("[data-copy]")) {
  const label = button.textContent;
  button.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(document.getElementById(button.dataset.copy).textContent);
      button.textContent = "Copied";
    } catch {
      button.textContent = "Select the text to copy it";
    }
    setTimeout(() => (button.textContent = label), 2000);
  });
}
