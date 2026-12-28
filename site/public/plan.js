const steps = [
  {
    title: "Double-entry tables",
    prompt: "Design a ledger where every payment has two sides",
    result: "Money that leaves one account always arrives in another. The database refuses anything else.",
    caught: "",
    facts: [
      [
        "Sent by",
        "Mara Lind, Claude Code"
      ],
      [
        "When",
        "Monday"
      ],
      [
        "Model tier",
        "Frontier"
      ],
      [
        "Cost",
        "$64"
      ],
      [
        "Pull requests",
        "3"
      ],
      [
        "Waited for",
        "Nothing"
      ]
    ],
    needs: []
  },
  {
    title: "Hold and release money",
    prompt: "Hold the amount first, take it when the shop ships",
    result: "A held amount cannot be spent twice. It goes back by itself after seven days.",
    caught: "",
    facts: [
      [
        "Sent by",
        "Mara Lind, Claude Code"
      ],
      [
        "When",
        "Tuesday"
      ],
      [
        "Model tier",
        "Frontier"
      ],
      [
        "Cost",
        "$92"
      ],
      [
        "Pull requests",
        "4"
      ],
      [
        "Waited for",
        "Double-entry tables"
      ]
    ],
    needs: [
      0
    ]
  },
  {
    title: "Daily payouts",
    prompt: "Pay each shop once a day, minus fees and refunds",
    result: "One payout per shop and currency, with a list of every payment in it.",
    caught: "",
    facts: [
      [
        "Sent by",
        "Mara Lind, Claude Code"
      ],
      [
        "When",
        "Wednesday afternoon to Thursday morning"
      ],
      [
        "Model tier",
        "Balanced"
      ],
      [
        "Cost",
        "$58"
      ],
      [
        "Pull requests",
        "3"
      ],
      [
        "Waited for",
        "Hold and release money"
      ]
    ],
    needs: [
      1
    ]
  },
  {
    title: "API contract",
    prompt: "Write the OpenAPI file for checkout",
    result: "Shops and the SDK could start before the code was finished.",
    caught: "",
    facts: [
      [
        "Sent by",
        "Ines Costa, Codex CLI"
      ],
      [
        "When",
        "Monday morning"
      ],
      [
        "Model tier",
        "Balanced"
      ],
      [
        "Cost",
        "$18"
      ],
      [
        "Pull requests",
        "2"
      ],
      [
        "Waited for",
        "Nothing"
      ]
    ],
    needs: []
  },
  {
    title: "POST /v1/checkout",
    prompt: "Build the endpoint from the OpenAPI file",
    result: "One request checks the limit, holds the money and answers with a payment id.",
    caught: "",
    facts: [
      [
        "Sent by",
        "Ines Costa, Codex CLI"
      ],
      [
        "When",
        "Tuesday"
      ],
      [
        "Model tier",
        "Balanced"
      ],
      [
        "Cost",
        "$86"
      ],
      [
        "Pull requests",
        "5"
      ],
      [
        "Waited for",
        "Double-entry tables, API contract"
      ]
    ],
    needs: [
      0,
      3
    ]
  },
  {
    title: "Safe retries",
    prompt: "Why is a customer charged twice after a timeout?",
    result: "The agent sent the request again after a timeout. Each request now has an idempotency key, so the second one changes nothing.",
    caught: "Double charge found before release",
    facts: [
      [
        "Sent by",
        "Ines Costa, OpenCode"
      ],
      [
        "When",
        "Wednesday morning"
      ],
      [
        "Model tier",
        "Balanced"
      ],
      [
        "Cost",
        "$44"
      ],
      [
        "Pull requests",
        "3"
      ],
      [
        "Waited for",
        "POST /v1/checkout"
      ]
    ],
    needs: [
      4
    ]
  },
  {
    title: "Limit per AI agent",
    prompt: "Give each AI agent a daily limit and a list of shops",
    result: "The company sets how much an agent may spend, and where.",
    caught: "",
    facts: [
      [
        "Sent by",
        "Kofi Mensah, Claude Code"
      ],
      [
        "When",
        "Monday afternoon to Tuesday morning"
      ],
      [
        "Model tier",
        "Balanced"
      ],
      [
        "Cost",
        "$52"
      ],
      [
        "Pull requests",
        "4"
      ],
      [
        "Waited for",
        "Nothing"
      ]
    ],
    needs: []
  },
  {
    title: "Approval over $500",
    prompt: "Ask a person before a payment over $500",
    result: "The payment waits, a manager gets a message, and the hold ends if nobody answers.",
    caught: "",
    facts: [
      [
        "Sent by",
        "Kofi Mensah, Claude Code"
      ],
      [
        "When",
        "Wednesday"
      ],
      [
        "Model tier",
        "Balanced"
      ],
      [
        "Cost",
        "$38"
      ],
      [
        "Pull requests",
        "3"
      ],
      [
        "Waited for",
        "Hold and release money, Limit per AI agent"
      ]
    ],
    needs: [
      1,
      6
    ]
  },
  {
    title: "Fix the race",
    prompt: "Make the limit check safe when two requests arrive at once",
    result: "The check and the hold now happen in one database transaction.",
    caught: "",
    facts: [
      [
        "Sent by",
        "Kofi Mensah, Claude Code"
      ],
      [
        "When",
        "Thursday morning"
      ],
      [
        "Model tier",
        "Frontier"
      ],
      [
        "Cost",
        "$49"
      ],
      [
        "Pull requests",
        "2"
      ],
      [
        "Waited for",
        "Review PR 418"
      ]
    ],
    needs: [
      11
    ]
  },
  {
    title: "Signed webhooks",
    prompt: "Sign each webhook and retry for 24 hours",
    result: "Shops can prove a message is real. One that is offline gets it later.",
    caught: "Signing key masked in the prompt",
    facts: [
      [
        "Sent by",
        "Lena Vogt, Codex CLI"
      ],
      [
        "When",
        "Wednesday"
      ],
      [
        "Model tier",
        "Balanced"
      ],
      [
        "Cost",
        "$47"
      ],
      [
        "Pull requests",
        "4"
      ],
      [
        "Waited for",
        "POST /v1/checkout"
      ]
    ],
    needs: [
      4
    ]
  },
  {
    title: "Python and TypeScript SDK",
    prompt: "Generate both SDKs from the OpenAPI file",
    result: "Routine work, so it went to a fast, cheap model.",
    caught: "",
    facts: [
      [
        "Sent by",
        "Lena Vogt, Codex CLI"
      ],
      [
        "When",
        "Thursday"
      ],
      [
        "Model tier",
        "Fast"
      ],
      [
        "Cost",
        "$33"
      ],
      [
        "Pull requests",
        "4"
      ],
      [
        "Waited for",
        "API contract, Safe retries"
      ]
    ],
    needs: [
      3,
      5
    ]
  },
  {
    title: "Review PR 418",
    prompt: "Review pull request 418: limit per AI agent",
    result: "Two requests at the same moment could both pass the limit. The agent wrote a test that shows it.",
    caught: "Overspending bug found in review",
    facts: [
      [
        "Sent by",
        "review-agent"
      ],
      [
        "When",
        "Wednesday afternoon"
      ],
      [
        "Model tier",
        "Balanced"
      ],
      [
        "Cost",
        "$29"
      ],
      [
        "Pull requests",
        "1"
      ],
      [
        "Waited for",
        "Hold and release money, Limit per AI agent"
      ]
    ],
    needs: [
      1,
      6
    ]
  },
  {
    title: "Contract tests",
    prompt: "Write tests for every line of the OpenAPI file",
    result: "96 tests, which run on each pull request.",
    caught: "",
    facts: [
      [
        "Sent by",
        "test-agent"
      ],
      [
        "When",
        "Tuesday morning to Wednesday morning"
      ],
      [
        "Model tier",
        "Fast"
      ],
      [
        "Cost",
        "$41"
      ],
      [
        "Pull requests",
        "3"
      ],
      [
        "Waited for",
        "API contract"
      ]
    ],
    needs: [
      3
    ]
  },
  {
    title: "Load test",
    prompt: "Let 1,000 agents pay at the same time",
    result: "No double charge and no limit broken. Agent checkout is ready.",
    caught: "",
    facts: [
      [
        "Sent by",
        "test-agent"
      ],
      [
        "When",
        "Thursday afternoon"
      ],
      [
        "Model tier",
        "Fast"
      ],
      [
        "Cost",
        "$23"
      ],
      [
        "Pull requests",
        "0"
      ],
      [
        "Waited for",
        "Safe retries, Fix the race"
      ]
    ],
    needs: [
      5,
      8
    ]
  }
];
const plan = document.getElementById("plan"), panel = document.getElementById("step"), links = plan.querySelector(".links");
const chips = [...plan.querySelectorAll(".st")].sort((a, b) => a.dataset.k - b.dataset.k);
let chosen = 11;
const draw = () => {
  links.replaceChildren();
  const box = plan.getBoundingClientRect(), wide = getComputedStyle(links).display !== "none";
  const pairs = steps.flatMap((s, k) => s.needs.map((n) => [n, k])).filter(([a, b]) => a === chosen || b === chosen);
  const near = new Set([chosen, ...pairs.flat()]);
  chips.forEach((c, k) => { c.classList.toggle("far", !near.has(k)); c.setAttribute("aria-pressed", String(k === chosen)); });
  if (!wide) return;
  for (const [a, b] of pairs) {
    const p = chips[a].getBoundingClientRect(), q = chips[b].getBoundingClientRect();
    const x1 = p.right - box.left - 2, y1 = p.top + p.height / 2 - box.top, x2 = q.left - box.left + 2, y2 = q.top + q.height / 2 - box.top;
    const line = document.createElementNS("http://www.w3.org/2000/svg", "path"), bend = Math.max(18, (x2 - x1) / 2);
    line.setAttribute("d", `M${x1} ${y1}C${x1 + bend} ${y1} ${x2 - bend} ${y2} ${x2} ${y2}`);
    links.append(line);
  }
};
const show = (k) => {
  chosen = k;
  const s = steps[k], q = (c) => panel.querySelector(c);
  q("h3").textContent = s.title; q("code").textContent = s.prompt; q(".res").textContent = s.result; q(".caught").textContent = s.caught;
  panel.querySelectorAll("dd").forEach((d, i) => (d.textContent = s.facts[i][1]));
  draw();
};
chips.forEach((c, k) => c.addEventListener("click", () => { show(k); panel.scrollIntoView({ block: "nearest" }); }));
document.getElementById("plan-hint").textContent += " Choose a step.";
new ResizeObserver(draw).observe(plan);
draw();
