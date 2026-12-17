# Cheap Online Vision & Multimodal Models Ranked by Cost per Task

> **Research date:** December 17, 2026  
> **Scope:** Hosted / online API vision-language models (not self-hosted), evaluated on **actual usage cost per image task** rather than raw per-million-token (`$/1M`) list prices.

---

## Why Ranking by `$/1M Tokens` Misleads for Vision Tasks

Raw `$/1M` token prices do **not** reflect how much a real vision call costs because three hidden multipliers control the bill:

1. **Image-to-Token Conversion Multipliers (up to 110× difference per `1024×1024` image):**
   - **Amazon Nova Lite 1.0:** Flat **`230` tokens/image** regardless of resolution (up to `8000×8000`), verified via AWS Nova Bedrock documentation.
   - **DeepSeek V4.1 Flash:** `14×14` patches with `downsample_ratio: 3` (`42×42 px/token`), capped at `max_image_tokens: 1024` (`config.json`) → **`625` tokens** for `1024×1024`.
   - **Qwen3-VL / Qwen3.5 / Qwen3.7 / Qwen3.8 / Qwen4:** `patch_size: 16` + `spatial_merge_size: 2` (`32×32 px/token`, verified via HuggingFace `preprocessor_config.json`) → **`1,024` tokens** for `1024×1024`.
   - **Google Gemini 2.5 Flash-Lite:** `258` tokens if both dimensions `≤ 384px`; above `384px`, cropped into `768×768`-scale tiles (`258` tokens/tile) → **`1,032` tokens** (`4 tiles`) at `1024×1024`.
   - **Google Gemini 3 / 3.1 & Gemma 4:** Configurable `media_resolution` / token budgets (`low: 280`, `medium: 560`, `high: 1,120`, `ultra_high: 2,240`).
   - **OpenAI Modern Patch Models (`gpt-6-luna`, `gpt-5.4-nano`, `gpt-5-mini`, `gpt-4.1-mini`):** `32×32` patches multiplied by a **model-specific multiplier** (`1.2×` verified for `gpt-5.6-luna`/`gpt-6-astra`/`gpt-5.4-nano`/`gpt-5-mini`, `1.5×` on deprecated `gpt-5-nano`, `1.62×` on `gpt-4.1-mini`, `2.46×` on deprecated `gpt-4.1-nano`) → **`1,229` to `2,520` tokens** at `1024×1024`.
   - **Meta Llama 4 Scout / Maverick:** `448×448` tiles (`256` visual tokens/tile) + global thumbnail → ~**`1,280` tokens** (`4 + 1` tiles) at `1024×1024`.
   - **Anthropic Claude (`haiku-5.5`, `haiku-4.5`), Z.ai (`glm-5.3-flash`), Mistral (`mistral-5-nano`, `mistral-5-flash`, `mistral-small-2603`):** `28×28` pixel blocks (`14×14` with `spatial_merge_size: 2` on GLM/Mistral; `⌈w/28⌉ × ⌈h/28⌉` on Claude) → **`1,369` tokens** at `1024×1024`.
   - **OpenAI Legacy Tile Penalty (`gpt-4o-mini`):** Charges **`2,833` base + `5,667` per `512px` tile** (`33.33×` penalty) → **`25,501` tokens** for a `1024×1024` high-detail image. At `$0.15/1M` input, `gpt-4o-mini` costs **`$3.93 per 1,000 tasks`** — **3.7× more expensive per task than Gemini 3 Flash** (`$0.50/$3.00`) and **17.6× more expensive than Claude Haiku 5.5**!
2. **Reasoning / Thinking Token Overhead:** Models that default to `high` or `max` reasoning effort (notably `GLM-5.3-Flash`, which defaults to `max`, and `Mistral 5 Nano`, which defaults to `high`) silently emit hundreds of thinking tokens billed at the higher **output** rate unless you explicitly pass `reasoning_effort="low"` or `"none"`.
3. **Free vs. Paid Endpoints:** Google AI Studio and OpenRouter `:free` tiers serve `Gemma 4 31B`, `Gemma 4 26B A4B`, `Gemini 2.5 Flash-Lite`, and `Gemini 3.1 Flash-Lite` at `$0` within rate limits (subject to free-tier data/rate policies).

---

## Standardized Cost-per-Task Workloads Used for Ranking

Every model below is ranked using **Cost per 1,000 High-Detail Extraction Tasks (`Task A`)**:

- **Task A (Primary Ranking — High-Detail Structured OCR / Label Extraction):**
  - `1 × 1024×1024` High-Detail image (`detail: "high"` or `media_resolution: "high"`)
  - `120` prompt text tokens (system instructions + JSON schema)
  - `150` output tokens (`reasoning_effort="low"/"none"` where supported — realistic blister pack, receipt, form, or JSON extraction)
- **Task B (Complex Visual Reasoning with Thinking ON):**
  - `1 × 1024×1024` High-Detail image + `200` prompt tokens + `600` output & reasoning tokens
- **Task C (Compressed / Thumbnail `512×512` Triage):**
  - `1 × 512×512` image (or `medium` `560` tokens where patch scaling isn't pixel-grid based) + `100` prompt tokens + `100` output tokens

---

## Full Ranking by Cost of Usage per Task (Sorted Cheapest → Most Expensive on Task A)

| Rank | Model & Endpoint ID | Hosted Providers | $/1M Input / Output | `1024×1024` Img Tokens | Task A (`$/1K tasks`) | Task B (`$/1K tasks`) | Task C (`$/1K tasks`) | Verified Vision Quality & Caveats |
|---:|---|---|---:|---:|---:|---:|---:|---|
| 1 | **Qwen4 35B A3B**<br>`qwen/qwen4-35b-a3b` | Qwen Cloud, OpenRouter (Venice/Chutes) | `$0.02 / $0.15` | `1,024` (`32×32`) | **`$0.0454`** | **`$0.1145`** | **`$0.0221`** | Strong 35B/3B MoE (`32×32` ViT confirmed in `config.json`, 1M ctx); AA Intelligence Index `24.7`. Lowest paid per-task cost. |
| 2 | **Qwen3.7 Flash**<br>`qwen/qwen3.7-flash` | Alibaba Cloud, OpenRouter | `$0.03 / $0.13` *(`<32K` ctx)* | `1,024` (`32×32`) | **`$0.0538`** | **`$0.1147`** | **`$0.0237`** | **Best 1st-party ultra-cheap VLM**: Alibaba direct endpoint; strong OCR/spatial reasoning (`OCRBench ~84.5`). Note: jumps to `$0.10/$0.40` above `32K` prompt tokens. |
| 3 | **Amazon Nova Lite 1.0**<br>`amazon/nova-lite-v1` | AWS Bedrock, OpenRouter | `$0.06 / $0.24` | **`230`** *(flat)* | **`$0.0570`** | `$0.1698` | `$0.0438` | Flat `230` tokens/image keeps high-res input tiny; good basic DocVQA (`92.4%`), but **weaker reasoning** (`MMMU 56.2%`) than Qwen/Gemma 4/Claude. |
| 4 | **DeepSeek V4.1 Flash (`1017`)**<br>`deepseek/deepseek-v4.1-flash-1017` | DeepSeek API, OpenRouter | `$0.045 / $0.25` | **`625`** (`42×42`, cap `1024`) | **`$0.0710`** | `$0.1871` | `$0.0410` | **Excellent document OCR & grounding**: Official card reports **`DocVQA 95.6%`**, `RefCOCO 86.0%`, `CVBench 77.9%`, `MMMU-Pro 56.5%`. Beats `-1214` on output cost. |
| 5 | **Z.ai GLM-5.3 Flash**<br>`z-ai/glm-5.3-flash` | Fireworks (`$0.0375/$0.125`), Z.ai, OpenRouter | `$0.042 / $0.184` | `1,369` (`28×28`) | **`$0.0901`** | `$0.1763` | `$0.0378` | 320B/18B MoE hybrid; strong visual coding/agents (`AA Coding 36.8`). **Gotcha:** defaults to `reasoning_effort="max"` — always set `"low"` for OCR! |
| 6 | **DeepSeek V4.1 Flash (`1214`)**<br>`deepseek/deepseek-v4.1-flash-1214` | OpenRouter | `$0.034 / $0.46` | **`625`** (`42×42`) | **`$0.0943`** | `$0.3040` | `$0.0581` | Cheaper input rate than `-1017`, but `$0.46/M` output makes Task A & B cost more overall. Base `v4.1-flash` is `$0.05/$0.48`. |
| 7 | **Mistral 5 Nano**<br>`mistralai/mistral-5-nano` | Mistral API, OpenRouter | `$0.0525 / $0.15` | `1,369` (`28×28`) | **`$0.1007`** | `$0.1724` | `$0.0392` | **Top compact generalist**: AA Intelligence Index **`35.7`** & **`82.4%` non-hallucination** (`95B/6.7B MoE`, 1M ctx). Set `reasoning_effort="low"` (defaults `high`). |
| 8 | **Qwen3.5 Flash**<br>`qwen/qwen3.5-flash-02-23` | Alibaba Cloud, OpenRouter | `$0.065 / $0.26` | `1,024` (`32×32`) | **`$0.1134`** | `$0.2356` | `$0.0491` | **Sweet-spot OCR champion**: `OCRBench ~84.5–88.8`, `DocVQA ~96.4`, `MMMU ~70.2`; consistent pricing up to 1M ctx. |
| 9 | **GPT-5 Nano** *(legacy)*<br>`openai/gpt-5-nano` | OpenAI, OpenRouter | `$0.05 / $0.40` | `1,536` (`1.5×`) | `$0.1428` | `$0.3268` | `$0.0642` | **Avoid for accuracy**: `MMMU 50.7–54.5%`, `OCRBench 74.7%`, `DocVQA 78.3%`; marked deprecated in OpenAI vision docs. |
| 10 | **Gemma 4 26B A4B**<br>`google/gemma-4-26b-a4b-it` | Google AI Studio (**Free**), OpenRouter (`:free` / Chutes `$0.032/$0.117`) | `$0.09 / $0.27` | `1,120` *(high)* / `560` *(med)* | **`$0.1521`** | `$0.2808` | `$0.0864` | **Best Open-Weight Accuracy/$**: Official Google card reports **`MMMU-Pro 73.8%`**, **`OmniDocBench edit dist 0.149`** *(lower=better)*, `MATH-Vision 82.4%`. Free tier `$0`. |
| 11 | **Gemini 2.5 Flash-Lite**<br>`google/gemini-2.5-flash-lite` | Google AI Studio (**Free**), OpenRouter | `$0.10 / $0.40` | `1,032` (`4×258`) | `$0.1752` | `$0.3632` | `$0.1532`* | Lightweight Gemini baseline. *Note: `512×512` still triggers `1,032` tiles; resizing to `≤384×384` uses `258` tok (`$0.0758/1K`). |
| 12 | **Llama 4 Scout**<br>`meta-llama/llama-4-scout` | OpenRouter, Groq (`$0.11/$0.34`) | `$0.10 / $0.30` | `1,280` (`448px` tiles) | **`$0.1850`** | `$0.3280` | `$0.0912` | **Proven high-speed DocVQA**: Meta card reports **`DocVQA 94.4%`**, `ChartQA 88.8%`, `MMMU 69.4%`. Ultra-fast inference on Groq LPU. |
| 13 | **Qwen3.5 35B A3B**<br>`qwen/qwen3.5-35b-a3b` | OpenRouter | `$0.065 / $0.75` | `1,024` (`32×32`) | **`$0.1869`** | `$0.5296` | `$0.0981` | **OCR & Medical VQA powerhouse**: Beats `GPT-5-mini` & `Claude Sonnet 4.5` on `OCRBench (91.0)`, `OmniDocBench score (89.3)`, `MMMU (81.4%)`, `SLAKE (78.7)`. |
| 14 | **Mistral 5 Flash**<br>`mistralai/mistral-5-flash` | Mistral API, OpenRouter | `$0.105 / $0.30` | `1,369` (`28×28`) | `$0.2013` | `$0.3447` | `$0.0784` | Larger 422B/24B-active sibling to Mistral 5 Nano with lower output pricing than Small 4 (`$0.30/M` vs `$0.60/M`). |
| 15 | **GPT-6 Luna**<br>`openai/gpt-6-luna` | OpenAI, Vertex, Bedrock, OpenRouter | `$0.10 / $0.50` *(Batch `$0.05/$0.25`)* | `1,229` *(1.2× GPT-5.6/6 family)* | **`$0.2099`** | `$0.4429` | `$0.0908` | **Cheapest strong OpenAI choice**: ~1.05M ctx, reliable structured JSON & OCR (`MMMU-Pro ~59–68%`). Batch API cuts Task A to `$0.105/1K`. |
| 16 | **Claude Haiku 5.5**<br>`anthropic/claude-haiku-5.5` | Anthropic, Vertex, Bedrock, OpenRouter | `$0.10 / $0.50` *(Batch `$0.05/$0.25`)* | `1,369` (`28×28`) | **`$0.2239`** | `$0.4569` | `$0.0961` | **Best Anthropic value**: 90% price cut vs Haiku 4.5, 1M ctx, `OSWorld 2.1 72.4%`, top-tier JSON reliability & adaptive thinking. Batch API = `$0.112/1K`. |
| 17 | **Qwen3.8 Flash**<br>`qwen/qwen3.8-flash` | Alibaba Cloud, OpenRouter | `$0.15 / $0.47` | `1,024` (`32×32`) | `$0.2421` | `$0.4656` | `$0.1004` | Flagship small Alibaba Flash reasoning model for documents, charts, and desktop agents (`32×32 px/tok`). |
| 18 | **Qwen3-VL 30B A3B Instruct**<br>`qwen/qwen3-vl-30b-a3b-instruct` | OpenRouter, DeepInfra | `$0.15 / $0.60` | `1,024` (`32×32`) | `$0.2616` | `$0.5436` | `$0.1134` | Pure non-thinking instruct VLM — predictable low latency with zero risk of runaway reasoning tokens. |
| 19 | **Gemma 4 31B**<br>`google/gemma-4-31b-it` | Google AI Studio (**Free**), OpenRouter (Chutes `$0.096/$0.296`) | `$0.20 / $0.40` | `1,120` *(high)* / `560` *(med)* | **`$0.3080`** | `$0.5040` | `$0.1720` | **Highest Quality Open-Weight Dense VLM**: **`MMMU-Pro 76.9%`**, **`OmniDocBench edit dist 0.131`** *(lower=better)*, `MATH-Vision 85.6%`, `MedXPertQA MM 61.3%`. Free on AI Studio. |
| 20 | **Mistral Small 4 (`2603`)**<br>`mistralai/mistral-small-2603` | Mistral API, OpenRouter | `$0.15 / $0.60` | `1,369` (`28×28`) | `$0.3134` | `$0.5954` | `$0.1291` | Apache 2.0 hybrid instruct/reasoning (`119B-A6B`, `MMMU-Pro 60.0%` reasoning); toggle `reasoning_effort="none"` for fast extraction. |
| 21 | **GPT-5.4 Nano**<br>`openai/gpt-5.4-nano` | OpenAI, Azure, OpenRouter | `$0.20 / $1.25` *(Batch `$0.10/$0.625`)* | `1,229` (`1.2×`) | `$0.4573` | `$1.0358` | `$0.3908` | Good OpenAI multimodal (`MMMU-Pro ~66.1%`), but pricier per task than GPT-6 Luna (`$0.210/1K`). **Warning:** `detail: "low"` can use more patches than `"high"`. |
| 22 | **Gemini 3.1 Flash-Lite**<br>`google/gemini-3.1-flash-lite` | Google AI Studio (**Free**), OpenRouter | `$0.25 / $1.50` *(Batch 50% off)* | `1,120` *(high)* / `560` *(med)* | `$0.5350` | `$1.2300` | `$0.3150` | Excellent GA Google model (`MMMU-Pro ~76.8%`, `DocVQA 91–95%`), >350 tok/s throughput; much more cost-effective at `medium` (`560` tok) or Free Tier. |
| 23 | **GPT-5 Mini** *(legacy)*<br>`openai/gpt-5-mini` | OpenAI, OpenRouter | `$0.25 / $2.00` | `1,229` (`1.2×`) | `$0.6372` | `$1.5573` | `$0.3020` | Strong vision (`MMMU 79.0%`, `OCRBench 82.1%`), but superseded on price/task by Qwen3.5-35B-A3B, Gemma 4 31B, Claude Haiku 5.5, and GPT-6 Luna. |
| 24 | **GPT-4.1 Mini**<br>`openai/gpt-4.1-mini` | OpenAI, OpenRouter | `$0.40 / $1.60` *(Batch `$0.20/$0.80`)* | `1,659` (`1.62×`) | `$0.9516` | `$1.7036` | `$0.8636` | Good accuracy (`MMMU 73.0%`), but `1.62×` multiplier & identical `low`/`high` resizing limit keep per-task cost nearly 10× above newer flash VLMs. |
| 25 | **Gemini 3 Flash Preview**<br>`google/gemini-3-flash-preview` | Google AI Studio (**Free**), OpenRouter | `$0.50 / $3.00` *(Batch `$0.25/$1.50`)* | `1,120` *(high)* / `560` *(med)* | `$1.0700` | `$2.4600` | `$0.6300` | Near-Pro Google vision/reasoning quality; costly on Task B thinking runs unless `media_resolution` is tuned or Free Tier is used. |
| 26 | **Mistral OCR 3** *(flat/page)*<br>`mistral-ocr-latest` | Mistral API | `Flat $2.00 / 1K pages` *(OCR 4 = `$4/1K`)* | Flat / page | `$2.0000` | `$2.0000` | `$2.0000` | **Specialized PDF pipeline only.** **18×–44× pricier** than VLM APIs for single-photo extraction; worth it only for multi-page PDF markdown without prompting. |
| 27 | **Claude Haiku 4.5** *(legacy)*<br>`anthropic/claude-haiku-4.5` | Anthropic, Vertex, Bedrock | `$1.00 / $5.00` | `1,369` (`28×28`) | `$2.2390` | `$4.5690` | `$0.9610` | **10× more expensive** than its direct successor **Claude Haiku 5.5** (`$0.224/1K` vs `$2.239/1K`). Migrate immediately. |
| 28 | **GPT-4o Mini** *(COST TRAP)*<br>`openai/gpt-4o-mini` | OpenAI, OpenRouter | `$0.15 / $0.60` | **`25,501`** *(2833+5667×4)* | **`$3.9331`** | **`$4.2151`** | **`$1.3500`** | **Worst cost-per-task trap.** `33.33×` tile inflation turns a `$0.15/M` model into the most expensive high-detail vision option on the list (`OCRBench v2 44.1%`). |

---

## Top Picks by Use Case (Cost vs. Vision Excellence)

### 1. Best Overall Quality-to-Cost Winner: **Qwen3.5 Flash (`$0.113 / 1K`) & Qwen3.5 35B A3B (`$0.187 / 1K`)**
- If you want **verified frontier-grade OCR, dense tiny-text extraction, and medical/table comprehension** (`OCRBench 91.0`, `OmniDocBench 89.3`, `SLAKE 78.7`, `MMMU 81.4%` for `35B-A3B`; `DocVQA ~96.4` for `Flash`) without breaking the bank, both beat **GPT-5 Mini** (`$0.637/1K`) and **Claude Haiku 4.5** (`$2.239/1K`) while costing **3.5×–20× less per task**.

### 2. Cheapest Strong Online Option Overall: **Qwen3.7 Flash (`$0.054 / 1K`) & DeepSeek V4.1 Flash `-1017` (`$0.071 / 1K`)**
- **Qwen3.7 Flash** (served directly by Alibaba at `$0.03/$0.13` under `32K` input tokens) processes **18,500+ high-detail `1024×1024` image tasks per $1**.
- **DeepSeek V4.1 Flash (`-1017`)** only consumes **`625` tokens per `1024×1024` image** thanks to its `42×42` downsample aligner while scoring **`95.6%` on DocVQA** (~14,000 high-detail tasks per `$1`).
- *(Even cheaper at **`$0.045 / 1K`**, **Qwen4 35B A3B** processes ~22,000 tasks per `$1`, though third-party OpenRouter endpoints host it and public standardized OCRBench tables are still sparse compared to Qwen3.5.)*

### 3. Best Zero-Cost / Open-Weight Frontier: **Gemma 4 31B & Gemma 4 26B A4B (`$0` Free Tier / `$0.15–$0.31 / 1K` paid)**
- **Gemma 4 31B** (`MMMU-Pro 76.9%`, `OmniDocBench 0.131`) and **Gemma 4 26B A4B** (`MMMU-Pro 73.8%`, `OmniDocBench 0.149`) are both available **free on Google AI Studio** (plus `:free` OpenRouter for 26B A4B/31B within rate limits), or ~`$0.15/1K` (`26B-A4B`) / `$0.086/1K` at `medium` `560`-token budget.

### 4. Best Big-Three Enterprise SLA Models: **Claude Haiku 5.5 (`$0.224 / 1K`) & GPT-6 Luna (`$0.210 / 1K`)**
- Both drop Task A to **`~$0.105–$0.112 / 1K`** via their **Batch APIs**, offer strict JSON/structured outputs + 1M context windows across OpenAI/Anthropic/Vertex/Bedrock, and cost **17×–19× less per image task** than `gpt-4o-mini`!

### 5. Recommended Configuration for `medicine_tracker` (Blister Pack / Strip Photo OCR)
- For future blister-pack photo extraction (small metallic/glossy print like `Paracetamol IP 650mg`, `Mfg/Exp MM/YYYY`), accuracy depends on resolution (`≥ 1024px` long edge, low hallucination, and strong small-text OCR):
  1. **Primary Low-Cost Production Pick:** `qwen/qwen3.5-flash-02-23` (`$0.113/1K`) or `qwen/qwen3.7-flash` (`$0.054/1K`) or `deepseek/deepseek-v4.1-flash-1017` (`$0.071/1K`).
  2. **Highest Accuracy Open / Free Tier Pick:** `google/gemma-4-31b-it` (or `gemma-4-26b-a4b-it`) on Google AI Studio (`$0` free tier, configurable `1,120` high-detail token budget) or `qwen/qwen3.5-35b-a3b` (`MedXpertQA-MM 61.4%`, `OCRBench 91.0`).
  3. **Enterprise Strict-JSON Pick:** `openai/gpt-6-luna` (`detail: "high"`) or `anthropic/claude-haiku-5.5`.
  4. **Settings to enforce in code:** Set `reasoning_effort: "low"` (or `"none"`) so the model doesn't waste output tokens thinking, downscale giant `4000×3000` phone camera photos to ~`1024–1280px` long edge before upload, and **never** use `gpt-4o-mini` or `gpt-4.1-nano`.

---

## Primary Sources & Verification Notes
- **Pricing & Model Metadata:** OpenRouter public API (`https://openrouter.ai/api/v1/models` & `/endpoints`), Google Gemini API Pricing (`https://ai.google.dev/gemini-api/docs/pricing`), Anthropic Claude Pricing (`https://platform.claude.com/docs/en/about-claude/pricing`), OpenAI API Pricing, Groq API Pricing, and Mistral OCR Pricing.
- **Image Token Formulas:** OpenAI Images & Vision Guide (`https://developers.openai.com/api/docs/guides/images-vision`), Google Gemini Image Understanding & Media Resolution (`https://ai.google.dev/gemini-api/docs/image-understanding`, `/media-resolution`), Anthropic Vision Docs (`https://platform.claude.com/docs/en/build-with-claude/vision`), Mistral Vision Capabilities (`https://docs.mistral.ai/capabilities/vision/`), AWS Bedrock Nova Image Docs, and HuggingFace model `config.json` / `preprocessor_config.json` / `params.json` (`Qwen/Qwen4-35B-A3B`, `Qwen/Qwen3.5-35B-A3B`, `zai-org/GLM-5.3-Flash`, `deepseek-ai/DeepSeek-V4.1-Flash`, `mistralai/Mistral-Small-4-119B-2603`, `mistralai/NemoChonk-Nano-95B-A7B-Preview`, `google/gemma-4-31b-it`).
- **Benchmarks:** Official HuggingFace model cards (`google/gemma-4-31b-it`, `Qwen/Qwen3.5-35B-A3B`, `deepseek-ai/DeepSeek-V4.1-Flash`, `mistralai/NemoChonk-Nano-95B-A7B-Preview`) and Meta Llama 4 / OpenAI / Anthropic / Google published evaluations.
