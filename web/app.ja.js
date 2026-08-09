// schemalab frontend (Japanese UI). Same logic as app.js — no build step, no
// framework — with UI strings translated. The API returns violation
// explanations as English prose (shared with the English page), so this
// page reconstructs the equivalent Japanese sentence from the same
// structured fields (table/determinant/dependents) the English page's
// explain() template on the Go side is built from, rather than translating
// the English string itself. Table/column names and DDL/SQL text are left
// untranslated since they're identifiers and code, not prose.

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
let baselineScenario = null; // /api/scenario/emissions のキャッシュ（要件注入前に必要）

async function api(path, opts) {
  const res = await fetch(path, {
    method: opts?.body ? 'POST' : 'GET',
    headers: opts?.body ? { 'Content-Type': 'application/json' } : undefined,
    body: opts?.body ? JSON.stringify(opts.body) : undefined,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || `リクエストが失敗しました（${res.status}）`);
  return data;
}

function escapeHtml(s) {
  return String(s).replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}

// analyze.go の explain() と同じ内容を、構造化フィールド（table/determinant/
// dependents）から日本語で組み立てる。英語の説明文を機械翻訳するのではなく、
// 同じ元データから作文することで、意味のズレを防いでいる。
function explainJa(v) {
  const deps = v.dependents.join('・');
  return `${v.table}では、${v.determinant}の値が複数行にわたって繰り返されており、そのたびに${deps}が常に同じ値になっています。これは${v.table}自身のキーに属さない関数従属（${v.determinant} → ${deps}）で、${v.determinant}ごとのデータが1か所にまとめられず、行が増えるたびにコピーされている状態です。修正する際は、そのコピーを1つずつ探して直す必要があります。`;
}

// migration_sql はCREATE TABLE / ALTER TABLE文そのものなので翻訳せず、末尾の
// 英語コメント行だけ、同じ構造化フィールドから日本語で組み立て直す。
function migrationSqlJa(v) {
  const lines = v.migration_sql.trim().split('\n');
  if (lines.length && lines[lines.length - 1].trim().startsWith('--')) {
    lines[lines.length - 1] = `-- ${v.table}.${v.determinant} は ${v.suggested_table}(${v.determinant}) への外部キーとして機能する`;
  }
  return lines.join('\n');
}

function renderTables(tables) {
  if (!tables || !tables.length) {
    tablesBox.innerHTML = '<p class="hint">テーブルがありません。</p>';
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
      <p>${escapeHtml(explainJa(v))}</p>
      <p class="hint">修正案 — <b>${escapeHtml(v.suggested_table)}</b> に分割する:</p>
      <pre>${escapeHtml(migrationSqlJa(v))}</pre>
      <button class="secondary ai-explain-btn" data-target="${id}">AIに解説してもらう</button>
      <div id="${id}"></div>
    </div>
  `;
}

function renderViolations(violations) {
  if (!violations || !violations.length) {
    violationsBox.innerHTML = '<p class="no-violations">サンプルデータに正規化違反は見つかりませんでした。</p>';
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
      analyzeError.textContent = `サンプルデータが正しいJSONではありません: ${e.message}`;
      return;
    }
  }
  try {
    const result = await api('/api/analyze', { body: { ddl, data } });
    renderTables(result.tables);
    renderViolations(result.violations);
  } catch (e) {
    analyzeError.textContent = e.message;
    tablesBox.innerHTML = '<p class="hint">DDLを解析すると、ここに構造が表示されます。</p>';
    violationsBox.innerHTML = '<p class="hint">まだ解析していません。</p>';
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
  return `<span class="count-badge ${n === 0 ? 'zero' : 'nonzero'}">${n}件の違反</span>`;
}

function renderCompare(naive, normalized, naiveLabel, normalizedLabel) {
  const col = (label, variant, cls) => `
    <div class="variant-col ${cls}">
      <h3>${escapeHtml(label)} ${countBadge((variant.violations || []).length)}</h3>
      ${(variant.violations || []).map(v => `
        <div class="violation">
          <div class="head">${escapeHtml(v.table)}: ${escapeHtml(v.determinant)} → ${v.dependents.map(escapeHtml).join(', ')}</div>
          <pre>${escapeHtml(migrationSqlJa(v))}</pre>
        </div>
      `).join('') || '<p class="no-violations">問題なし — 冗長性は検出されませんでした。</p>'}
    </div>
  `;
  compareBox.innerHTML = col(naiveLabel, naive, 'naive') + col(normalizedLabel, normalized, 'normalized');
}

const SCOPE3_DESCRIPTION_JA = '新要件：GHGプロトコルのScope 3カテゴリのうち、各排出量エントリがどのカテゴリに属するかを、カテゴリ名・説明とともに記録する。';

loadScenarioBtn.addEventListener('click', async () => {
  scenarioDesc.textContent = '読み込み中…';
  try {
    const raw = await api('/api/scenario/emissions');
    baselineScenario = raw;
    scenarioDesc.textContent = 'ベースライン：非正規化された排出量テーブルと、その正規化版を並べています。';
    renderCompare(raw.naive, raw.normalized, '非正規化（Before）', '正規化（Before）');
    injectRequirementBtn.disabled = false;
  } catch (e) {
    scenarioDesc.textContent = `シナリオの読み込みに失敗しました: ${e.message}`;
  }
});

injectRequirementBtn.addEventListener('click', async () => {
  scenarioDesc.textContent = '要件を注入中…';
  try {
    const result = await api('/api/scenario/emissions/requirement', { body: {} });
    scenarioDesc.textContent = SCOPE3_DESCRIPTION_JA;
    renderCompare(result.naive, result.normalized, '非正規化（Scope 3追加後）', '正規化（Scope 3追加後）');
  } catch (e) {
    scenarioDesc.textContent = `要件の注入に失敗しました: ${e.message}`;
  }
});

// --- WebLLM: 検出済みの違反を解説する（すべてクライアント側で実行） ---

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
  loadModelBtn.title = 'WebGPU対応ブラウザが必要です（例: デスクトップ版Chrome、Edgeなど）。';
  aiStatus.textContent = 'このブラウザはWebGPUに対応していないため、ブラウザ内AIモデルは実行できません。上の決定的な解析機能は問題なくご利用いただけます。';
}

loadModelBtn.addEventListener('click', async () => {
  loadModelBtn.disabled = true;
  aiStatus.textContent = 'WebLLMを読み込み中…';
  try {
    const webllm = await import('https://esm.run/@mlc-ai/web-llm');
    const modelId = pickModel(webllm.prebuiltAppConfig.model_list);
    aiStatus.textContent = `${modelId} を読み込み中…`;

    webllmEngine = await webllm.CreateMLCEngine(modelId, {
      initProgressCallback: (report) => { aiStatus.textContent = report.text; },
    });

    aiStatus.textContent = `準備完了（${modelId}）。ブラウザ内でローカル実行中です。各違反の「AIに解説してもらう」をクリックしてください。`;
  } catch (e) {
    aiStatus.textContent = `AIモデルを読み込めませんでした: ${e.message}`;
    loadModelBtn.disabled = false;
  }
});

async function explainViolation(violation, targetEl) {
  if (!webllmEngine) {
    targetEl.innerHTML = '<p class="hint">まず上のボタンでAIモデルを読み込んでください。</p>';
    return;
  }
  targetEl.innerHTML = '<p class="hint">考え中…</p>';
  const prompt = [
    'あなたはデータベース正規化の専門家ではないチームメイトに、正規化違反の検出結果を説明します。',
    '以下の関数従属は、あなた自身ではなく決定的なアナライザーが実際のサンプル行をグループ化して見つけたものです：',
    `テーブル: ${violation.table}`,
    `カラム「${violation.determinant}」が決定する項目: ${violation.dependents.join(', ')}`,
    `アナライザーの説明: ${explainJa(violation)}`,
    `提案されているマイグレーション:\n${migrationSqlJa(violation)}`,
    '',
    '本番環境でなぜこれがリスクになるか（更新異常やデータの食い違いのシナリオ）、提案された',
    'マイグレーションが何を解決するかを、日本語で3〜4文の平易な文章で説明してください。上記に',
    'ない事実を創作しないこと。自分がこれを発見したかのように主張しないこと。',
  ].join('\n');

  try {
    const completion = await webllmEngine.chat.completions.create({
      messages: [{ role: 'user', content: prompt }],
      temperature: 0.2,
    });
    targetEl.innerHTML = `<div class="ai-explanation">${escapeHtml(completion.choices[0].message.content.trim())}</div>`;
  } catch (e) {
    targetEl.innerHTML = `<p class="error">AIの解説に失敗しました: ${escapeHtml(e.message)}</p>`;
  }
}
