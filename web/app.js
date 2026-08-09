// schemalab frontend. No build step, no framework — same spirit as the
// sqllab/routelab demo pages. WebLLM is dynamically imported only when the
// visitor clicks "Load AI model," so the page never pulls in a large
// dependency (or downloads a ~1GB model) unless asked to.

const ddlBox = document.getElementById('ddlBox');
const dataBox = document.getElementById('dataBox');
const analyzeBtn = document.getElementById('analyzeBtn');
const loadNaiveBtn = document.getElementById('loadNaiveBtn');
const loadNormalizedBtn = document.getElementById('loadNormalizedBtn');
const analyzeError = document.getElementById('analyzeError');
const tablesBox = document.getElementById('tablesBox');
const violationsBox = document.getElementById('violationsBox');

const loadScenarioBtn = document.getElementById('loadScenarioBtn');
const injectRequirementBtn = document.getElementById('injectRequirementBtn');
const scenarioDesc = document.getElementById('scenarioDesc');
const compareBox = document.getElementById('compareBox');

const loadModelBtn = document.getElementById('loadModelBtn');
const aiStatus = document.getElementById('aiStatus');

let webllmEngine = null;
let baselineScenario = null; // cached /api/scenario/emissions response, needed before injecting the requirement

async function api(path, opts) {
  const res = await fetch(path, {
    method: opts?.body ? 'POST' : 'GET',
    headers: opts?.body ? { 'Content-Type': 'application/json' } : undefined,
    body: opts?.body ? JSON.stringify(opts.body) : undefined,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || `request failed (${res.status})`);
  return data;
}

function escapeHtml(s) {
  return String(s).replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}

function renderTables(tables) {
  if (!tables || !tables.length) {
    tablesBox.innerHTML = '<p class="hint">No tables.</p>';
    return;
  }
  tablesBox.innerHTML = tables.map(t => `
    <div class="table-card">
      <div class="tname">${escapeHtml(t.name)}</div>
      ${t.columns.map(c => `
        <div class="col${t.primary_key && t.primary_key.includes(c.name) ? ' pk' : ''}">
          ${escapeHtml(c.name)} <span style="opacity:.7">${escapeHtml(c.type)}${c.not_null ? ' NOT NULL' : ''}</span>${t.primary_key && t.primary_key.includes(c.name) ? ' 🔑' : ''}
        </div>`).join('')}
      ${(t.foreign_keys || []).map(fk => `<div class="fk">FK: ${escapeHtml(fk.column)} → ${escapeHtml(fk.ref_table)}(${escapeHtml(fk.ref_column)})</div>`).join('')}
    </div>
  `).join('');
}

function violationCard(v, idx) {
  const id = `ai-explain-${idx}-${Math.random().toString(36).slice(2, 8)}`;
  return `
    <div class="violation" data-violation='${escapeHtml(JSON.stringify(v))}'>
      <div class="head">${escapeHtml(v.table)}: ${escapeHtml(v.determinant)} → ${v.dependents.map(escapeHtml).join(', ')}</div>
      <p>${escapeHtml(v.explanation)}</p>
      <p class="hint">Suggested fix — extract into <b>${escapeHtml(v.suggested_table)}</b>:</p>
      <pre>${escapeHtml(v.migration_sql)}</pre>
      <button class="secondary ai-explain-btn" data-target="${id}">Explain with AI</button>
      <div id="${id}"></div>
    </div>
  `;
}

function renderViolations(violations) {
  if (!violations || !violations.length) {
    violationsBox.innerHTML = '<p class="no-violations">No normalization violations detected in the sample data.</p>';
    return;
  }
  violationsBox.innerHTML = violations.map(violationCard).join('');
  violationsBox.querySelectorAll('.ai-explain-btn').forEach(btn => {
    btn.addEventListener('click', () => {
      const card = btn.closest('.violation');
      const violation = JSON.parse(card.dataset.violation);
      explainViolation(violation, document.getElementById(btn.dataset.target));
    });
  });
}

async function runAnalysis(ddl, dataText) {
  analyzeError.textContent = '';
  let data = {};
  if (dataText && dataText.trim()) {
    try {
      data = JSON.parse(dataText);
    } catch (e) {
      analyzeError.textContent = `Sample data isn't valid JSON: ${e.message}`;
      return;
    }
  }
  try {
    const result = await api('/api/analyze', { body: { ddl, data } });
    renderTables(result.tables);
    renderViolations(result.violations);
  } catch (e) {
    analyzeError.textContent = e.message;
    tablesBox.innerHTML = '<p class="hint">Analyze some DDL to see its structure here.</p>';
    violationsBox.innerHTML = '<p class="hint">Nothing analyzed yet.</p>';
  }
}

analyzeBtn.addEventListener('click', () => runAnalysis(ddlBox.value, dataBox.value));

function loadPreset(variant) {
  ddlBox.value = variant.ddl.trim();
  dataBox.value = JSON.stringify(variant.data, null, 2);
  runAnalysis(ddlBox.value, dataBox.value);
}

loadNaiveBtn.addEventListener('click', async () => {
  const s = baselineScenario || (baselineScenario = await api('/api/scenario/emissions'));
  loadPreset(s.naive);
});
loadNormalizedBtn.addEventListener('click', async () => {
  const s = baselineScenario || (baselineScenario = await api('/api/scenario/emissions'));
  loadPreset(s.normalized);
});

function countBadge(n) {
  return `<span class="count-badge ${n === 0 ? 'zero' : 'nonzero'}">${n} violation${n === 1 ? '' : 's'}</span>`;
}

function renderCompare(naive, normalized, naiveLabel, normalizedLabel) {
  const col = (label, variant, cls) => `
    <div class="variant-col ${cls}">
      <h3>${escapeHtml(label)} ${countBadge((variant.violations || []).length)}</h3>
      ${(variant.violations || []).map(v => `
        <div class="violation">
          <div class="head">${escapeHtml(v.table)}: ${escapeHtml(v.determinant)} → ${v.dependents.map(escapeHtml).join(', ')}</div>
          <pre>${escapeHtml(v.migration_sql)}</pre>
        </div>
      `).join('') || '<p class="no-violations">Clean — no redundancy detected.</p>'}
    </div>
  `;
  compareBox.innerHTML = col(naiveLabel, naive, 'naive') + col(normalizedLabel, normalized, 'normalized');
}

loadScenarioBtn.addEventListener('click', async () => {
  scenarioDesc.textContent = 'Loading…';
  try {
    const raw = await api('/api/scenario/emissions');
    baselineScenario = raw;
    scenarioDesc.textContent = 'Baseline: a naive, denormalized emissions table next to its normalized redesign.';
    renderCompare(raw.naive, raw.normalized, 'Naive (before)', 'Normalized (before)');
    injectRequirementBtn.disabled = false;
  } catch (e) {
    scenarioDesc.textContent = `Failed to load scenario: ${e.message}`;
  }
});

injectRequirementBtn.addEventListener('click', async () => {
  scenarioDesc.textContent = 'Injecting requirement…';
  try {
    const result = await api('/api/scenario/emissions/requirement', { body: {} });
    scenarioDesc.textContent = result.description;
    renderCompare(result.naive, result.normalized, 'Naive (after Scope 3)', 'Normalized (after Scope 3)');
  } catch (e) {
    scenarioDesc.textContent = `Failed to inject requirement: ${e.message}`;
  }
});

// --- WebLLM: explain an already-detected violation, entirely client-side ---

const PREFERRED_MODELS = ['Qwen2.5-1.5B-Instruct', 'Llama-3.2-3B-Instruct', 'Qwen2.5-0.5B-Instruct'];

function pickModel(modelList) {
  for (const name of PREFERRED_MODELS) {
    const found = modelList.find(m => m.model_id.includes(name));
    if (found) return found.model_id;
  }
  return modelList[0]?.model_id;
}

if (!navigator.gpu) {
  loadModelBtn.disabled = true;
  loadModelBtn.title = 'Requires a WebGPU-capable browser (e.g. desktop Chrome or Edge).';
  aiStatus.textContent = 'Your browser does not support WebGPU, so the in-browser AI model can\'t run here. Deterministic analysis above still works fully.';
}

loadModelBtn.addEventListener('click', async () => {
  loadModelBtn.disabled = true;
  aiStatus.textContent = 'Loading WebLLM…';
  try {
    const webllm = await import('https://esm.run/@mlc-ai/web-llm');
    const modelId = pickModel(webllm.prebuiltAppConfig.model_list);
    aiStatus.textContent = `Loading ${modelId}…`;

    webllmEngine = await webllm.CreateMLCEngine(modelId, {
      initProgressCallback: (report) => { aiStatus.textContent = report.text; },
    });

    aiStatus.textContent = `Ready (${modelId}), running locally in your browser. Click "Explain with AI" on any violation.`;
  } catch (e) {
    aiStatus.textContent = `Could not load the AI model: ${e.message}`;
    loadModelBtn.disabled = false;
  }
});

async function explainViolation(violation, targetEl) {
  if (!webllmEngine) {
    targetEl.innerHTML = '<p class="hint">Load the AI model first (button above).</p>';
    return;
  }
  targetEl.innerHTML = '<p class="hint">Thinking…</p>';
  const prompt = [
    'You are explaining a database normalization finding to a teammate who is not a database specialist.',
    'A deterministic analyzer (not you) found this functional dependency by grouping real sample rows:',
    `Table: ${violation.table}`,
    `Column "${violation.determinant}" determines: ${violation.dependents.join(', ')}`,
    `Analyzer's explanation: ${violation.explanation}`,
    `Suggested migration:\n${violation.migration_sql}`,
    '',
    'In 3-4 plain-English sentences, explain why this is risky in production (an update anomaly',
    'or data-drift scenario) and what the suggested migration fixes. Do not invent facts beyond',
    'what was given above; do not claim to have found this yourself.',
  ].join('\n');

  try {
    const completion = await webllmEngine.chat.completions.create({
      messages: [{ role: 'user', content: prompt }],
      temperature: 0.2,
    });
    targetEl.innerHTML = `<div class="ai-explanation">${escapeHtml(completion.choices[0].message.content.trim())}</div>`;
  } catch (e) {
    targetEl.innerHTML = `<p class="error">AI explanation failed: ${escapeHtml(e.message)}</p>`;
  }
}
