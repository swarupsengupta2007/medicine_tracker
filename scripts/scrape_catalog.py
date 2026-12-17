#!/usr/bin/env python3
"""Multi-site Indian medicine catalog scraper for medicine_tracker.

Scrapes publicly accessible Indian pharmacy and medical reference pages
across six websites (1mg, Practo, PharmEasy, Apollo Pharmacy, Medkart,
Zeelab Pharmacy), normalizes compositions and therapeutic categories to
match the medicine_tracker backend schema, deduplicates across sources,
and writes a canonical 7-column CSV catalog.
"""

from __future__ import annotations

import argparse
import concurrent.futures
import csv
import gzip
import html as html_lib
import json
import os
import random
import re
import sys
import threading
import time
import urllib.error
import urllib.request
from dataclasses import dataclass, field
from typing import Callable, Iterable, Optional

USER_AGENT = "MedTrackerCatalogBot/1.0 (+https://github.com/swarup/medicine_tracker)"

CANONICAL_HEADERS = [
    "brand_name",
    "composition_raw",
    "manufacturer",
    "dosage_form",
    "pack_size",
    "suggested_category",
    "barcode",
]

# Pre-seeded therapeutic categories in backend/internal/db/migrations/001_init.sql
# Matched with regex word boundaries (\b...\b) to eliminate substring false positives.
CATEGORY_RULES: list[tuple[str, tuple[str, ...]]] = [
    (
        "Antibiotics",
        (
            "antibiotic",
            "antibiotics",
            "antibacterial",
            "anti-infective",
            "antiinfective",
            "penicillin",
            "cephalosporin",
            "macrolide",
            "fluoroquinolone",
            "tetracycline",
            "aminoglycoside",
            "carbapenem",
            "antiviral",
            "anthelmintic",
            "antiparasitic",
            "antiprotozoal",
            "antimalarial",
            "antifungal",
            "amoxycillin",
            "amoxicillin",
            "ampicillin",
            "piperacillin",
            "tazobactam",
            "clavulanic acid",
            "sulbactam",
            "azithromycin",
            "cefixime",
            "cefpodoxime",
            "cefuroxime",
            "ceftriaxone",
            "cefoperazone",
            "ceftazidime",
            "cefepime",
            "cefadroxil",
            "cephalexin",
            "meropenem",
            "imipenem",
            "amikacin",
            "gentamicin",
            "gentamycin",
            "vancomycin",
            "teicoplanin",
            "ciprofloxacin",
            "ofloxacin",
            "levofloxacin",
            "norfloxacin",
            "moxifloxacin",
            "doxycycline",
            "minocycline",
            "metronidazole",
            "ornidazole",
            "tinidazole",
            "secnidazole",
            "albendazole",
            "mebendazole",
            "ivermectin",
            "linezolid",
            "clarithromycin",
            "erythromycin",
            "roxithromycin",
            "clindamycin",
            "nitrofurantoin",
            "acyclovir",
            "valacyclovir",
            "oseltamivir",
            "fluconazole",
            "itraconazole",
            "voriconazole",
            "hydroxychloroquine",
            "sulfamethoxazole",
            "trimethoprim",
            "rifaximin",
        ),
    ),
    (
        "Supplements & Vitamins",
        (
            "vitamin",
            "vitamins",
            "multivitamin",
            "mineral",
            "minerals",
            "supplement",
            "supplements",
            "nutritional",
            "haematinic",
            "hematinic",
            "erythropoietin",
            "epoetin",
            "cholecalciferol",
            "calcitriol",
            "ergocalciferol",
            "calcium carbonate",
            "calcium citrate",
            "methylcobalamin",
            "mecobalamin",
            "cyanocobalamin",
            "folic acid",
            "l-methylfolate",
            "ferrous",
            "carbonyl iron",
            "ferric",
            "elemental calcium",
            "calcium",
            "alfacalcidol",
            "zinc sulphate",
            "zinc gluconate",
            "biotin",
            "niacinamide",
            "nicotinamide",
            "pyridoxine",
            "thiamine",
            "riboflavin",
            "ascorbic acid",
            "tocopherol",
            "omega-3",
            "coenzyme q10",
            "ubidecarenone",
            "l-carnitine",
            "amino acid",
        ),
    ),
    (
        "Stomach & Digestion",
        (
            "gastro",
            "gastrointestinal",
            "antacid",
            "antacids",
            "acidity",
            "acid reflux",
            "gerd",
            "peptic ulcer",
            "anti-ulcer",
            "antiulcer",
            "proton pump",
            "h2 blocker",
            "antiemetic",
            "anti-emetic",
            "probiotic",
            "laxative",
            "antidiarrheal",
            "antidiarrhoeal",
            "antispasmodic",
            "digestive",
            "hepatoprotective",
            "constipation",
            "diarrhoea",
            "diarrhea",
            "nausea",
            "vomiting",
            "pantoprazole",
            "omeprazole",
            "rabeprazole",
            "esomeprazole",
            "lansoprazole",
            "dexlansoprazole",
            "domperidone",
            "levosulpiride",
            "itopride",
            "ondansetron",
            "metoclopramide",
            "ranitidine",
            "famotidine",
            "sucralfate",
            "magaldrate",
            "simethicone",
            "milk of magnesia",
            "liquid paraffin",
            "sodium picosulfate",
            "magnesium hydroxide",
            "aluminium hydroxide",
            "dicyclomine",
            "drotaverine",
            "mebeverine",
            "hyoscine",
            "lactulose",
            "bisacodyl",
            "ispaghula",
            "polyethylene glycol",
            "racecadotril",
            "loperamide",
            "ursodeoxycholic acid",
            "silymarin",
            "pancreatin",
            "lactobacillus",
            "saccharomyces boulardii",
        ),
    ),
    (
        "Allergy & Cold",
        (
            "allergy",
            "allergic",
            "anti-allergic",
            "antiallergic",
            "antihistamine",
            "antihistamines",
            "anti-asthmatic",
            "antiasthmatic",
            "asthma",
            "copd",
            "respiratory",
            "cough",
            "common cold",
            "cold & flu",
            "expectorant",
            "antitussive",
            "mucolytic",
            "bronchodilator",
            "decongestant",
            "nasal spray",
            "rhinitis",
            "levocetirizine",
            "cetirizine",
            "fexofenadine",
            "loratadine",
            "desloratadine",
            "bilastine",
            "ebastine",
            "hydroxyzine",
            "chlorpheniramine",
            "pheniramine",
            "montelukast",
            "phenylephrine",
            "oxymetazoline",
            "xylometazoline",
            "ambroxol",
            "bromhexine",
            "guaifenesin",
            "guaiphenesin",
            "dextromethorphan",
            "codeine",
            "terbutaline",
            "salbutamol",
            "levosalbutamol",
            "budesonide",
            "formoterol",
            "salmeterol",
            "fluticasone",
            "tiotropium",
            "ipratropium",
            "acebrophylline",
            "theophylline",
            "doxofylline",
            "acetylcysteine",
        ),
    ),
    (
        "Pain & Fever",
        (
            "pain analgesic",
            "pain analgesics",
            "analgesic",
            "analgesics",
            "nsaid",
            "nsaids",
            "non-steroidal anti-inflammatory",
            "nonsteroidal anti-inflammatory",
            "antipyretic",
            "antipyretics",
            "fever",
            "pain relief",
            "migraine",
            "muscle relaxant",
            "rheumatoid arthritis",
            "osteoarthritis",
            "paracetamol",
            "acetaminophen",
            "ibuprofen",
            "aceclofenac",
            "diclofenac",
            "aspirin",
            "naproxen",
            "ketorolac",
            "piroxicam",
            "etoricoxib",
            "celecoxib",
            "lornoxicam",
            "indomethacin",
            "mefenamic acid",
            "nimesulide",
            "tramadol",
            "tapentadol",
            "thiocolchicoside",
            "chlorzoxazone",
            "tizanidine",
            "methocarbamol",
            "baclofen",
            "sumatriptan",
            "serratiopeptidase",
            "trypsin",
            "chymotrypsin",
            "diacerein",
            "glucosamine",
        ),
    ),
    (
        "Chronic / Daily",
        (
            "diabetes",
            "diabetic",
            "antidiabetic",
            "anti-diabetic",
            "glycemic",
            "hypertension",
            "anti-hypertensive",
            "antihypertensive",
            "cardiac",
            "cardiovascular",
            "antianginal",
            "cholesterol",
            "lipid lowering",
            "hypolipidemic",
            "statin",
            "thyroid",
            "epilepsy",
            "anticonvulsant",
            "antiepileptic",
            "antidepressant",
            "anxiolytic",
            "antipsychotic",
            "anticoagulant",
            "antiplatelet",
            "urology",
            "bph",
            "acarbose",
            "metformin",
            "glimepiride",
            "gliclazide",
            "glipizide",
            "voglibose",
            "pioglitazone",
            "sitagliptin",
            "vildagliptin",
            "teneligliptin",
            "linagliptin",
            "empagliflozin",
            "dapagliflozin",
            "insulin",
            "amlodipine",
            "cilnidipine",
            "nifedipine",
            "telmisartan",
            "losartan",
            "olmesartan",
            "valsartan",
            "ramipril",
            "enalapril",
            "lisinopril",
            "metoprolol",
            "atenolol",
            "nebivolol",
            "bisoprolol",
            "carvedilol",
            "propranolol",
            "atorvastatin",
            "rosuvastatin",
            "fenofibrate",
            "clopidogrel",
            "prasugrel",
            "ticagrelor",
            "warfarin",
            "rivaroxaban",
            "apixaban",
            "dabigatran",
            "levothyroxine",
            "thyroxine",
            "thyroid",
            "carbimazole",
            "tamsulosin",
            "silodosin",
            "finasteride",
            "dutasteride",
            "terazosin",
            "levetiracetam",
            "phenobarbitone",
            "phenobarbital",
            "phenytoin",
            "valproate",
            "carbamazepine",
            "oxcarbazepine",
            "brivaracetam",
            "pregabalin",
            "gabapentin",
            "amitriptyline",
            "escitalopram",
            "sertraline",
            "fluoxetine",
            "alprazolam",
            "clonazepam",
            "lorazepam",
            "furosemide",
            "torasemide",
            "torsemide",
            "spironolactone",
            "chlorthalidone",
            "hydrochlorothiazide",
            "sacubitril",
            "digoxin",
            "isosorbide",
            "nicorandil",
            "allopurinol",
            "febuxostat",
            "darifenacin",
            "solifenacin",
            "mirabegron",
        ),
    ),
    (
        "First Aid",
        (
            "antiseptic",
            "povidone iodine",
            "povidone-iodine",
            "chlorhexidine",
            "cetrimide",
            "silver sulfadiazine",
            "bandage",
            "gauze",
            "wound dressing",
            "oral rehydration",
            "ors",
            "rehydration salt",
            "hydrogen peroxide",
            "framycetin",
        ),
    ),
]

EYE_EAR_KEYWORDS = (
    "ophthalmic",
    "ophthalmological",
    "otic",
    "eye drop",
    "eye drops",
    "ear drop",
    "ear drops",
    "eye ointment",
    "glaucoma",
    "conjunctivitis",
    "artificial tears",
    "carboxymethylcellulose",
    "hydroxypropyl methylcellulose",
    "timolol",
    "latanoprost",
    "travoprost",
    "bimatoprost",
    "brimonidine",
    "dorzolamide",
    "olopatadine",
    "fluorometholone",
    "nepafenac",
    "bromfenac",
    "tropicamide",
    "cyclopentolate",
    "pilocarpine",
    "tobramycin",
    "neomycin",
    "paradichlorobenzene",
    "benzocaine",
)

SKIN_TOPICAL_KEYWORDS = (
    "dermatological",
    "topical",
    "scabicide",
    "acne",
    "eczema",
    "psoriasis",
    "emollient",
    "ketoconazole",
    "clotrimazole",
    "luliconazole",
    "terbinafine",
    "sertaconazole",
    "miconazole",
    "mupirocin",
    "fusidic acid",
    "clobetasol",
    "betamethasone",
    "mometasone",
    "halobetasol",
    "desonide",
    "adapalene",
    "isotretinoin",
    "tretinoin",
    "clindamycin",
    "benzoyl peroxide",
    "permethrin",
    "salicylic acid",
    "dithranol",
    "coal tar",
    "calamine",
    "hydroquinone",
    "minoxidil",
    "tacrolimus",
    "zinc pyrithione",
)

COMPILED_CATEGORY_RULES: list[tuple[str, list[re.Pattern[str]]]] = [
    (cat, [re.compile(rf"\b{re.escape(kw)}\b", re.I) for kw in kws])
    for cat, kws in CATEGORY_RULES
]
COMPILED_EYE_EAR = [re.compile(rf"\b{re.escape(kw)}\b", re.I) for kw in EYE_EAR_KEYWORDS]
COMPILED_SKIN_TOPICAL = [re.compile(rf"\b{re.escape(kw)}\b", re.I) for kw in SKIN_TOPICAL_KEYWORDS]

UPPER_TOKENS = frozenset(
    {
        "SR",
        "XR",
        "ER",
        "CR",
        "MR",
        "MD",
        "DT",
        "OD",
        "BD",
        "DS",
        "DSR",
        "IV",
        "IM",
        "LS",
        "FX",
        "HCL",
        "D3",
        "B12",
        "K2",
        "ORS",
        "BP",
        "IP",
        "AL",
        "LC",
        "CV",
        "LB",
        "AF",
        "OZ",
        "XT",
        "BAK",
        "D",
        "M",
        "H",
        "F",
        "L",
        "CH",
        "MF",
        "SP",
        "KZ",
        "GM",
    }
)

PRACTO_PRIORITY_SLUGS = (
    "analgesic",
    "nonsteroidal-anti-inflammatory",
    "non-steroidal-anti-inflammatory",
    "antipyretic",
    "anti-migraine",
    "muscle-relaxant",
    "antibiotic",
    "penicillin",
    "cephalosporin",
    "macrolide",
    "fluoroquinolone",
    "tetracycline",
    "antifungal",
    "anthelmintic",
    "antiviral",
    "antacid",
    "proton-pump",
    "h2-receptor",
    "antiemetic",
    "laxative",
    "antidiarrheal",
    "antispasmodic",
    "antihistamine",
    "anti-asthmatic",
    "bronchodilator",
    "antitussive",
    "expectorant",
    "decongestant",
    "corticosteroid",
    "vitamin",
    "mineral",
    "iron",
    "calcium",
    "antidiabetic",
    "antihypertensive",
    "statin",
    "thyroid",
    "ophthalmic",
    "antiseptic",
    "antiplatelet",
    "anticonvulsant",
)

HOUSEHOLD_STAPLE_SLUGS = (
    "dolo-650",
    "crocin",
    "calpol",
    "combiflam",
    "augmentin",
    "azithral",
    "pan-d",
    "pan-40",
    "pantocid",
    "montair",
    "allegra",
    "shelcal",
    "zincovit",
    "becosules",
    "neurobion",
    "limcee",
    "betadine",
    "volini",
    "digene",
    "gelusil",
    "electral",
    "saridon",
    "meftal",
    "cyclopam",
    "sinarest",
    "asthalin",
    "glycomet",
    "telma",
    "ecosprin",
    "thyronorm",
    "soframycin",
    "otrivin",
    "candid",
    "refresh-tears",
    "moxikind",
    "ciplox",
    "oflox",
    "avil",
    "atarax",
    "dulcoflex",
    "ondem",
    "emeset",
    "vomikind",
    "drotin",
    "zerodol",
    "hifenac",
    "taxim",
    "zifi",
    "burnol",
    "nasivion",
    "budecort",
    "foracort",
    "levolin",
    "norflox",
    "sporlac",
    "econorm",
    "udiliv",
    "omez",
    "atorva",
    "rosuvas",
    "moov",
)


class BlockedError(RuntimeError):
    """Raised when a target server returns HTTP 403/429/503 or an access block."""


@dataclass
class MedicineRecord:
    brand_name: str
    composition_raw: str
    manufacturer: str = ""
    dosage_form: str = ""
    pack_size: str = ""
    suggested_category: str = "Other"
    barcode: str = ""
    source: str = ""
    canonical_key: str = ""
    sources: set[str] = field(default_factory=set)

    def dedup_key(self) -> str:
        return f"{self.brand_name.strip().lower()}||{self.canonical_key}"


def fetch_text(url: str, timeout: int = 16) -> str:
    """Fetch a URL politely using an honest User-Agent and decode UTF-8 text."""
    req = urllib.request.Request(
        url,
        headers={
            "User-Agent": USER_AGENT,
            "Accept": "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
            "Accept-Encoding": "gzip",
        },
    )
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            if resp.status in (403, 429):
                raise BlockedError(f"HTTP {resp.status} for {url}")
            raw = resp.read()
            enc = (resp.headers.get("Content-Encoding") or "").lower()
            if "gzip" in enc or url.endswith(".gz") or raw[:2] == b"\x1f\x8b":
                raw = gzip.decompress(raw)
            return raw.decode("utf-8", errors="ignore")
    except urllib.error.HTTPError as exc:
        if exc.code in (403, 429, 503):
            raise BlockedError(f"HTTP {exc.code} for {url}") from exc
        raise


def fetch_sitemap_locs(url: str) -> list[str]:
    """Return all <loc> URLs contained inside an XML or gzipped sitemap."""
    txt = fetch_text(url, timeout=20)
    return [html_lib.unescape(u.strip()) for u in re.findall(r"<loc>(.*?)</loc>", txt) if u.strip()]


def fetch_many_sitemaps(urls: list[str], workers: int = 6) -> list[list[str]]:
    """Fetch multiple sitemaps concurrently to avoid serial startup stalls."""
    results: list[list[str]] = [[] for _ in urls]
    with concurrent.futures.ThreadPoolExecutor(max_workers=workers) as pool:
        future_map = {pool.submit(fetch_sitemap_locs, u): idx for idx, u in enumerate(urls)}
        for fut in concurrent.futures.as_completed(future_map):
            idx = future_map[fut]
            try:
                results[idx] = fut.result()
            except Exception:
                results[idx] = []
    return results


def sample_evenly(items: list[str], limit: int) -> list[str]:
    """Pick up to `limit` evenly spaced items while preserving determinism."""
    if limit <= 0 or len(items) <= limit:
        return list(items)
    step = len(items) / float(limit)
    out: list[str] = []
    seen: set[int] = set()
    for i in range(limit):
        idx = min(len(items) - 1, int(i * step))
        while idx in seen and idx + 1 < len(items):
            idx += 1
        seen.add(idx)
        out.append(items[idx])
    return out


def prioritize_household_urls(all_urls: list[str], limit: int) -> list[str]:
    """Ensure core everyday Indian household medicines are represented alongside an even sample."""
    priority: list[str] = []
    seen: set[str] = set()
    for slug in HOUSEHOLD_STAPLE_SLUGS:
        matches = [u for u in all_urls if f"/{slug}" in u]
        for m in matches[:2]:
            if m not in seen:
                seen.add(m)
                priority.append(m)
    remaining = max(0, limit - len(priority))
    rest_pool = [u for u in all_urls if u not in seen]
    return priority[:limit] + sample_evenly(rest_pool, remaining)


def strip_tags(raw: str) -> str:
    """Remove HTML tags and unescape entities."""
    clean = re.sub(r"<[^>]+>", " ", raw)
    return re.sub(r"\s+", " ", html_lib.unescape(clean)).strip()


def extract_balanced_json(text: str, anchor: str) -> Optional[dict]:
    """Decode the first JSON object starting after `anchor`."""
    pos = text.find(anchor)
    if pos < 0:
        return None
    brace = text.find("{", pos + len(anchor))
    if brace < 0:
        return None
    try:
        obj, _ = json.JSONDecoder().raw_decode(text[brace:])
        return obj if isinstance(obj, dict) else None
    except json.JSONDecodeError:
        return None


def extract_ld_blocks(html: str) -> list[dict]:
    """Parse all valid JSON-LD blocks (dict or list) from an HTML document."""
    blocks: list[dict] = []
    for raw in re.findall(r'<script[^>]*type=["\']application/ld\+json["\'][^>]*>(.*?)</script>', html, re.S):
        try:
            parsed = json.loads(raw.strip(), strict=False)
        except json.JSONDecodeError:
            continue
        if isinstance(parsed, dict):
            blocks.append(parsed)
        elif isinstance(parsed, list):
            blocks.extend(x for x in parsed if isinstance(x, dict))
    return blocks


def clean_spaces(text: str) -> str:
    return re.sub(r"\s+", " ", text or "").strip()


def smart_title_case(text: str) -> str:
    """Normalize ALL-CAPS or odd-cased drug/marketer names while keeping clinical tokens."""
    clean = clean_spaces(text)
    if not clean:
        return ""
    if not clean.isupper() and sum(c.islower() for c in clean) >= 2:
        # Still normalize ugly unit casings like 80Mg -> 80mg, 100Ml -> 100ml
        clean = re.sub(
            r"(\d+(?:\.\d+)?)\s*(Mg|Mcg|Ml|Gm|Iu)\b",
            lambda m: m.group(1) + m.group(2).lower(),
            clean,
        )
        return clean

    out: list[str] = []
    for tok in clean.split(" "):
        if "-" in tok:
            sub = [smart_title_part(p) for p in tok.split("-")]
            out.append("-".join(sub))
        else:
            out.append(smart_title_part(tok))
    return " ".join(out)


def smart_title_part(tok: str) -> str:
    upper = tok.upper()
    if upper in UPPER_TOKENS:
        return upper
    if re.fullmatch(r"\d+(?:\.\d+)?(?:MG|MCG|G|GM|ML|IU|%)", upper):
        return tok.lower()
    if len(tok) <= 1:
        return upper
    return tok[0].upper() + tok[1:].lower()


def normalize_strength(raw: str) -> str:
    """Mirror model.NormalizeStrength plus '.0' decimal cleanup."""
    s = clean_spaces(raw).lower()
    s = re.sub(r"\s*/\s*", "/", s)
    s = re.sub(r"\b(\d+)\.0+\b", r"\1", s)
    s = re.sub(r"(\d)\s+([a-zA-Z%/]+)", r"\1\2", s)
    s = re.sub(r"(\d)gm\b", r"\1g", s)
    s = re.sub(r"%\s+(w/w|w/v)\b", r"% \1", s)
    s = re.sub(r"%(w/w|w/v)\b", r"% \1", s)
    return s


# Order: parenthesized strength (ignoring trailing dosage/release tags), tail strength, Apollo hyphen strength
PAREN_STRENGTH_RE = re.compile(
    r"^(.*?)\s*\(([^()]+)\)(?:\s*\((?:sustained|extended|controlled|modified|delayed)\s+release\)|\s+(?:tablet|capsule|gel|cream|syrup|ointment|drops|solution))*\s*$",
    re.I,
)
TAIL_STRENGTH_RE = re.compile(
    r"^(.*?)\s+(\d+(?:\.\d+)?\s*(?:%\s*(?:w/w|w/v)|mg|mcg|g|gm|ml|iu|%|w/w|w/v|million|billion|units|mu|lakh)(?:\s*/\s*\d*(?:\.\d+)?\s*(?:ml|g|gm|mg|mcg|l|iu|tablet|capsule|5ml|[a-z]+))?)$",
    re.I,
)
DOSE_VOL_SPLIT_RE = re.compile(
    r"(\d+(?:\.\d+)?\s*(?:mg|mcg|g|gm|iu|%))\s*/\s*(\d+(?:\.\d+)?\s*(?:ml|g|gm|mg|mcg|l))",
    re.I,
)
DOSE_PAREN_VOL_RE = re.compile(
    r"(\d+(?:\.\d+)?\s*(?:mg|mcg|g|gm|iu))\s*\((\d+(?:\.\d+)?\s*(?:ml|g|gm))\)\s*$",
    re.I,
)
APOLLO_HYPHEN_RE = re.compile(
    r"^(.*?)-(\d+(?:\.\d+)?(?:/\d+(?:\.\d+)?)?\s*(?:%\s*(?:w/w|w/v)|mg|mcg|g|gm|ml|iu|%|w/w|w/v|mu|million|billion)(?:[-/]\d+(?:\.\d+)?\s*(?:mg|mcg|g|ml|iu|%))?)$",
    re.I,
)


def clean_ingredient_name(raw: str) -> str:
    """Clean synonyms ('Chlorthalidone / Chlortalidone', 'Cholecalciferol/Vitamin D3') and casing."""
    name = clean_spaces(raw)
    if "/" in name:
        parts = [clean_spaces(p) for p in name.split("/") if clean_spaces(p)]
        # Medkart/PharmEasy often append synonyms like Vitamin D3 or Acetaminophen after '/'
        if parts:
            name = parts[0]
            if name.lower() == "vitamin b9" and len(parts) > 1:
                name = parts[1]
    name = re.sub(r"[-,:;]+$", "", name).strip()
    if name.isupper() or name.islower():
        name = re.sub(r"\b([a-zA-Z])([a-zA-Z]*)\b", lambda m: m.group(1).upper() + m.group(2).lower(), name)
        name = re.sub(r"\bHcl\b", "HCl", name)
    return clean_spaces(name)


def parse_ingredient_chunk(chunk: str) -> Optional[tuple[str, str]]:
    """Parse one active ingredient chunk into (name, normalized_strength)."""
    part = clean_spaces(chunk)
    # Strip release annotations either inside trailing parens or bare at end
    part = re.sub(
        r"\s*(?:\((?:sustained|extended|controlled|modified|delayed)\s+release\)|(?:sustained|extended|controlled|modified|delayed)\s+release)\s*$",
        "",
        part,
        flags=re.I,
    )
    # Compact spaced dose/volume expressions ('120 MG / 5 ML' -> '120 MG/5 ML', '100 MG (5ML)' -> '(100 MG/5ML)')
    part = DOSE_VOL_SPLIT_RE.sub(r"\1/\2", part)
    part = DOSE_PAREN_VOL_RE.sub(r"(\1/\2)", part)
    if not part or part.lower() in {"na", "n/a", "none", "null", "not applicable"}:
        return None
    if "..." in part or "…" in part:
        return None

    m = PAREN_STRENGTH_RE.match(part)
    if m:
        name = clean_ingredient_name(m.group(1))
        strength = normalize_strength(m.group(2))
        if name:
            return name, strength

    m = TAIL_STRENGTH_RE.match(part)
    if m:
        name = clean_ingredient_name(m.group(1))
        strength = normalize_strength(m.group(2))
        if name:
            return name, strength

    m = APOLLO_HYPHEN_RE.match(part)
    if m:
        name = clean_ingredient_name(m.group(1).replace("-", " "))
        strength = normalize_strength(m.group(2).replace("-", "/"))
        if name:
            return name, strength

    cleaned = clean_ingredient_name(part)
    if 2 <= len(cleaned) <= 70:
        return cleaned, ""
    return None


def normalize_composition(raw: str) -> tuple[str, str]:
    """Return (composition_raw, canonical_key) matching medicine_tracker Go model."""
    text = html_lib.unescape(raw or "").strip()
    if not text or len(text) > 260 or "..." in text or "…" in text:
        return "", ""
    if "." in text and not re.search(r"\d\.\d|\bw/w|\bw/v|\bI\.P\.", text, re.I):
        if len(text) > 90:
            return "", ""

    parsed: list[tuple[str, str]] = []
    for piece in text.split("+"):
        item = parse_ingredient_chunk(piece)
        if item:
            parsed.append(item)

    if not parsed:
        return "", ""

    canon_pairs = sorted((n.lower(), s.lower()) for n, s in parsed)
    canon_key = "|".join(f"{n}:{s}" for n, s in canon_pairs)

    formatted_parts = [f"{n} ({s})" if s else n for n, s in parsed]
    return " + ".join(formatted_parts), canon_key


DOSAGE_FORM_RULES: list[tuple[re.Pattern[str], str]] = [
    (re.compile(r"\b(?:eye drops?|ear drops?|nasal drops?|drops?)\b", re.I), "Drops"),
    (re.compile(r"\b(?:inhaler|rotacaps?|respules?|mdi|dpi|transhaler)\b", re.I), "Inhaler"),
    (re.compile(r"\bointment\b", re.I), "Ointment"),
    (re.compile(r"\b(?:capsule|capsules|caps?|softgel|softgels)\b", re.I), "Capsule"),
    (re.compile(r"\b(?:oral\s+gel|gel)\b", re.I), "Gel"),
    (re.compile(r"\bcream\b", re.I), "Cream"),
    (re.compile(r"\b(?:injection|injections|infusion|vial|ampoule|prefilled syringe)\b", re.I), "Injection"),
    (re.compile(r"\b(?:nasal spray|spray)\b", re.I), "Spray"),
    (re.compile(r"\b(?:syrup|suspension|oral liquid|elixir|expectorant|dry syrup)\b", re.I), "Syrup"),
    (re.compile(r"\b(?:solution|lotion|wash|gargle|mouthwash|liquid)\b", re.I), "Solution"),
    (re.compile(r"\b(?:powder|sachet|granules?)\b", re.I), "Powder"),
    (re.compile(r"\b(?:tablet|tablets|tabs?|lozenges?)\b", re.I), "Tablet"),
]


def normalize_dosage_form(raw: str, hint: str = "") -> str:
    """Normalize dosage form using word boundaries to prevent substring collisions."""
    # Evaluate hint/product title before raw schema form so 'Thrombophob Gel' stays Gel
    text = f"{hint or ''} {raw or ''}"
    for pattern, target in DOSAGE_FORM_RULES:
        if pattern.search(text):
            return target
    return "Other"


COSMETIC_OR_DEVICE_RE = re.compile(
    r"\b(?:test\s+strips?|foaming\s+cleanser|face\s+wash|face\s+serum|shower\s+gel|body\s+wash|moisturi[sz]er|under\s+eye\s+cream|breast\s+cream|hair\s+oil|shampoo|conditioner|sunscreen|lip\s+balm|deodorant)\b",
    re.I,
)


def clean_brand_name(raw: str, dosage_form: str = "", pack_hint: str = "") -> str:
    """Remove trailing retail pack noise while keeping dosage form suffix consistent."""
    name = clean_spaces(html_lib.unescape(raw))
    if not name or COSMETIC_OR_DEVICE_RE.search(name):
        return ""
    name = re.sub(
        r"\b(?:strip|bottle|box|tube|jar|pack|packet|vial|ampoule|sachet)s?\s+of\s+\d+\s*[a-z/()]*\s*(?:oral\s+drop|oral/vaginal/rectal|tablet|capsule|suspension|syrup|drops|lotion|cream|gel)?s?\b",
        "",
        name,
        flags=re.I,
    )
    name = re.sub(r"\b\d+(?:'s|'S|s|S)\s*$", "", name)
    name = re.sub(r"\s{2,}", " ", name).strip(" -|,")
    if pack_hint and name.lower().endswith(pack_hint.lower()):
        name = name[: -len(pack_hint)].strip(" -|,")
    name = smart_title_case(name)

    if (
        dosage_form
        and dosage_form != "Other"
        and dosage_form.lower() not in name.lower()
        and not re.search(r"\b(?:tab|cap|syr|inj|gel|cream|oint|drop|lotion|spray|powder|solution|inhaler)\b", name, re.I)
    ):
        name = f"{name} {dosage_form}"
    return name


def normalize_manufacturer(raw: str) -> str:
    """Normalize manufacturer / marketer string."""
    m = clean_spaces(strip_tags(raw))
    m = re.sub(r"^[A-Za-z]\)\s*", "", m)
    m = re.sub(r"^by\s+", "", m, flags=re.I)
    if not m or m.lower() in {"na", "n/a", "none", "unknown"}:
        return ""
    if m.isupper():
        m = smart_title_case(m)
    m = re.sub(r"\bPvt\.?\s*Ltd\.?\b", "Pvt Ltd", m, flags=re.I)
    m = re.sub(r"\bLtd\.?\b", "Ltd", m, flags=re.I)
    return clean_spaces(m).rstrip(".")


def normalize_pack_size(raw: str, dosage_form: str = "") -> str:
    """Standardize pack size strings like '15 Tablets in Strip' or '100ml Bottle'."""
    p = clean_spaces(strip_tags(raw))
    if not p:
        return ""
    p = re.sub(r"Tablet\(s\)", "Tablets", p, flags=re.I)
    p = re.sub(r"Capsule\(s\)", "Capsules", p, flags=re.I)
    m_pair = re.fullmatch(r"(\d+(?:\.\d+)?)\s+(Strip|Bottle|Box|Tube|Vial|Jar|Sachet|Pack)", p, re.I)
    if m_pair:
        qty, container = m_pair.group(1), m_pair.group(2).title()
        if container == "Bottle" and dosage_form in ("Syrup", "Drops", "Solution"):
            return f"{qty}ml {container}"
        if dosage_form in ("Tablet", "Capsule", "Inhaler"):
            noun = dosage_form if qty == "1" else f"{dosage_form}s"
            return f"{qty} {noun} in {container}"
        return f"{qty} {container}"
    if re.fullmatch(r"\d+(?:\.\d+)?", p):
        if dosage_form == "Tablet":
            return f"{p} {'Tablet' if p == '1' else 'Tablets'}"
        if dosage_form == "Capsule":
            return f"{p} {'Capsule' if p == '1' else 'Capsules'}"
        if dosage_form in ("Syrup", "Drops", "Solution"):
            return f"{p}ml"
        if dosage_form in ("Cream", "Ointment", "Gel", "Powder"):
            return f"{p}g"
        return f"{p} {'Unit' if p == '1' else 'Units'}"
    return p


def infer_suggested_category(
    clinical_hints: str,
    fallback_hints: str,
    dosage_form: str,
    comp_raw: str,
) -> str:
    """Map clinical class and active salts cleanly to the 10 seeded categories.

    Uses two passes so noisy side-effect or indication prose ('ear infection',
    'stomach upset') only acts as a fallback when active composition and
    therapeutic class do not match.
    """
    primary_blob = f" {comp_raw} {clinical_hints} ".lower()

    # Topical / ophthalmic / otic routing respects dosage form to avoid misclassifying oral drugs
    if dosage_form == "Drops":
        if any(rx.search(primary_blob) for rx in COMPILED_EYE_EAR):
            return "Eye & Ear"
    if dosage_form in ("Cream", "Ointment", "Gel", "Solution", "Other"):
        if any(kw in primary_blob for kw in ("povidone", "chlorhexidine", "silver sulfadiazine")):
            return "First Aid"
        if any(rx.search(primary_blob) for rx in COMPILED_SKIN_TOPICAL):
            return "Skin & Topical"

    for category, patterns in COMPILED_CATEGORY_RULES:
        if any(rx.search(primary_blob) for rx in patterns):
            return category

    if dosage_form == "Inhaler":
        return "Allergy & Cold"
    if dosage_form in ("Cream", "Ointment", "Gel"):
        return "Skin & Topical"

    if fallback_hints:
        fb = f" {fallback_hints} ".lower()
        if dosage_form == "Drops" and any(rx.search(fb) for rx in COMPILED_EYE_EAR):
            return "Eye & Ear"
        if dosage_form in ("Cream", "Ointment", "Gel", "Solution", "Other") and any(rx.search(fb) for rx in COMPILED_SKIN_TOPICAL):
            return "Skin & Topical"
        for category, patterns in COMPILED_CATEGORY_RULES:
            if any(rx.search(fb) for rx in patterns):
                return category

    return "Other"


# -------------------- Site Parsers & URL Discovery --------------------


def discover_1mg_urls(limit: int) -> list[str]:
    shards = [u for u in fetch_sitemap_locs("https://www.1mg.com/sitemap.xml") if "sitemap_drugs_" in u]
    picked_shards = sample_evenly(shards, min(len(shards), max(12, limit // 25)))
    per_shard = max(2, (limit // len(picked_shards)) + 2)
    urls: list[str] = []
    for locs in fetch_many_sitemaps(picked_shards):
        drug_locs = [u for u in locs if "/drugs/" in u]
        urls.extend(sample_evenly(drug_locs, per_shard))
    return sample_evenly(urls, limit)


def parse_1mg(url: str, html: str) -> Optional[MedicineRecord]:
    state = extract_balanced_json(html, "window.__INITIAL_STATE__")
    if not state:
        return None
    sd = state.get("drugPageReducer", {}).get("staticData") or {}
    sku = sd.get("sku") or {}
    raw_name = sku.get("name") or sd.get("pageTitleData", {}).get("header") or ""

    comp_html = (sku.get("summary") or {}).get("salt_composition", {}).get("display_text", "")
    comp_text = strip_tags(comp_html)
    if not comp_text:
        for attr in (sd.get("generalInformation") or {}).get("attributesData") or []:
            if (attr.get("label") or "").lower() == "contains":
                comp_text = attr.get("value") or ""
                break

    comp_raw, canon_key = normalize_composition(comp_text)
    if not comp_raw:
        return None

    marketer = (sku.get("marketer") or {}).get("name") or (sku.get("manufacturer") or {}).get("name") or ""
    if not marketer:
        marketer = sku.get("label") or ""

    pack_m = re.search(
        r'textAdditional[^"]*">([^<]*(?:tablet|capsule|ml|gm|g|vial|sachet|drop|tube|bottle|inhaler|spray)[^<]*)<',
        html,
        re.I,
    )
    pack_raw = pack_m.group(1) if pack_m else (sku.get("pack_form") or "")
    dosage_form = normalize_dosage_form(raw_name, sku.get("pack_form") or "")
    brand_name = clean_brand_name(raw_name, dosage_form)
    if not brand_name:
        return None

    tclass = sku.get("therapeutic_class") or ""
    action_cls = " ".join(
        str(a.get("value") or "")
        for a in (sd.get("factBoxData") or {}).get("attributesData") or []
        if (a.get("label") or "").lower() == "action class"
    )
    uses_txt = strip_tags(str(sd.get("productUses") or ""))[:220]
    cat = infer_suggested_category(f"{brand_name} {tclass} {action_cls}", uses_txt, dosage_form, comp_raw)

    return MedicineRecord(
        brand_name=brand_name,
        composition_raw=comp_raw,
        manufacturer=normalize_manufacturer(marketer),
        dosage_form=dosage_form,
        pack_size=normalize_pack_size(pack_raw, dosage_form),
        suggested_category=cat,
        source="1mg",
        canonical_key=canon_key,
    )


def discover_practo_urls(limit: int) -> list[str]:
    all_sms = fetch_sitemap_locs("https://www.practo.com/practopedia-sitemap.xml")
    prioritized = [u for u in all_sms if any(slug in u for slug in PRACTO_PRIORITY_SLUGS)]
    picked_sms = sample_evenly(prioritized or all_sms, min(len(prioritized or all_sms), 42))
    per_shard = max(3, (limit // len(picked_sms)) + 2)
    urls: list[str] = []
    for locs in fetch_many_sitemaps(picked_sms):
        med_locs = [u for u in locs if "/medicine-info/" in u]
        urls.extend(sample_evenly(med_locs, per_shard))
    return sample_evenly(urls, limit)


def parse_practo(url: str, html: str) -> Optional[MedicineRecord]:
    rx = extract_balanced_json(html, "window.__REDUX_STATE__")
    if not rx:
        return None
    brand = rx.get("product_reducer", {}).get("brand") or {}
    raw_name = brand.get("name") or ""
    if not raw_name:
        return None

    if (brand.get("compositionType") or "").upper() == "FDC" or "+" in (brand.get("salt") or ""):
        comp_source = brand.get("salt") or ""
    else:
        salt = brand.get("salt") or ""
        strength = str(brand.get("strength") or "").strip()
        unit = str(brand.get("strengthUnit") or "").strip()
        comp_source = f"{salt} ({strength}{unit})" if (salt and strength) else salt

    comp_raw, canon_key = normalize_composition(comp_source)
    if not comp_raw:
        return None

    dosage_form = normalize_dosage_form(brand.get("dosageForm") or "", raw_name)
    brand_name = clean_brand_name(raw_name, dosage_form)
    if not brand_name:
        return None

    cls_txt = str((brand.get("classification") or {}).get("category") or "")
    uses = " ".join(str(u.get("name") or "") for u in (brand.get("usage") or {}).get("listText") or [])
    cat = infer_suggested_category(f"{brand_name} {cls_txt}", uses, dosage_form, comp_raw)

    return MedicineRecord(
        brand_name=brand_name,
        composition_raw=comp_raw,
        manufacturer=normalize_manufacturer(brand.get("manufacturer") or ""),
        dosage_form=dosage_form,
        pack_size="",
        suggested_category=cat,
        source="practo",
        canonical_key=canon_key,
    )


def discover_pharmeasy_urls(limit: int) -> list[str]:
    rx_sms = fetch_sitemap_locs("https://pharmeasy.in/sitemaps/sitemap-prescription-medicines.xml")
    picked_rx = sample_evenly(rx_sms, min(len(rx_sms), 18))
    per_shard = max(5, (limit // max(1, len(picked_rx))) + 2)
    urls: list[str] = []
    for locs in fetch_many_sitemaps(picked_rx):
        med_locs = [u for u in locs if "/online-medicine-order/" in u]
        urls.extend(sample_evenly(med_locs, per_shard))
    return sample_evenly(urls, limit)


def parse_pharmeasy(url: str, html: str) -> Optional[MedicineRecord]:
    m = re.search(r'<script id="__NEXT_DATA__" type="application/json">(.*?)</script>', html, re.S)
    if not m:
        return None
    try:
        nd = json.loads(m.group(1))
    except json.JSONDecodeError:
        return None

    pd = nd.get("props", {}).get("pageProps", {}).get("productDetails") or {}
    raw_name = pd.get("name") or ""
    if not raw_name:
        return None

    comp_source = ""
    comps = pd.get("compositions") or []
    if isinstance(comps, list) and comps:
        comp_source = str(comps[0].get("name") or "")
    if not comp_source and pd.get("molecule"):
        mol = str(pd.get("molecule") or "")
        s_vals = [v.strip() for v in str(pd.get("drugStrengthValue") or "").split("+")]
        s_units = [u.strip() for u in str(pd.get("drugStrengthUnit") or "").split("+")]
        mol_parts = [p.strip() for p in mol.split("+")]
        built = []
        for idx, mp in enumerate(mol_parts):
            sv = s_vals[idx] if idx < len(s_vals) else ""
            su = s_units[idx] if idx < len(s_units) else ""
            built.append(f"{mp} ({sv}{su})" if sv else mp)
        comp_source = " + ".join(built)

    comp_raw, canon_key = normalize_composition(comp_source)
    if not comp_raw:
        return None

    dosage_form = normalize_dosage_form(pd.get("dosageForm") or "", raw_name)
    pack_size = normalize_pack_size(pd.get("measurementUnit") or pd.get("packform") or "", dosage_form)
    brand_name = clean_brand_name(raw_name, dosage_form, pack_size)
    if not brand_name:
        return None

    therapy = f"{brand_name} {pd.get('therapyNames') or ''} {pd.get('therapy') or ''} {pd.get('categoryName') or ''}"
    cat = infer_suggested_category(therapy, "", dosage_form, comp_raw)
    if cat == "Other" and pd.get("isChronic"):
        cat = "Chronic / Daily"

    return MedicineRecord(
        brand_name=brand_name,
        composition_raw=comp_raw,
        manufacturer=normalize_manufacturer(pd.get("manufacturer") or ""),
        dosage_form=dosage_form,
        pack_size=pack_size,
        suggested_category=cat,
        source="pharmeasy",
        canonical_key=canon_key,
    )


def discover_apollo_urls(limit: int) -> list[str]:
    rx_sms = fetch_sitemap_locs("https://www.apollopharmacy.in/sitemap/sitemap-pharma-rx.xml")
    otc_sms = fetch_sitemap_locs("https://www.apollopharmacy.in/sitemap/sitemap-pharma-otc.xml")
    picked = sample_evenly(rx_sms, min(len(rx_sms), 16)) + sample_evenly(otc_sms, min(len(otc_sms), 3))
    per_shard = max(4, (limit // max(1, len(picked))) + 2)
    urls: list[str] = []
    priority_pool: list[str] = []
    for locs in fetch_many_sitemaps(picked):
        med_locs = [u for u in locs if "/medicine/" in u or "/otc/" in u]
        for slug in HOUSEHOLD_STAPLE_SLUGS:
            for m in (u for u in med_locs if f"/{slug}" in u):
                priority_pool.append(m)
                break
        urls.extend(sample_evenly(med_locs, per_shard))
    return prioritize_household_urls(priority_pool + urls, limit)


def decode_apollo_rsc(html: str) -> str:
    chunks = re.findall(r'self\.__next_f\.push\(\[1,"(.*?)"\]\)</script>', html, re.S)
    out = []
    for c in chunks:
        try:
            out.append(json.loads('"' + c + '"'))
        except json.JSONDecodeError:
            out.append(c)
    return "".join(out)


def parse_apollo(url: str, html: str) -> Optional[MedicineRecord]:
    rsc = decode_apollo_rsc(html)
    pd = extract_balanced_json(rsc, '"productDetails":')
    if not pd:
        return None

    raw_name = pd.get("short_name") or pd.get("name") or pd.get("eng_name") or ""
    if not raw_name:
        return None

    comp_m = re.search(r'"key":"composition","content":"([^"]+)"|"title":"Composition","content":"([^"]+)"|"nonProprietaryName":"([^"]+)"', rsc)
    comp_source = next((g for g in comp_m.groups() if g), "") if comp_m else ""

    comp_raw, canon_key = normalize_composition(comp_source)
    if not comp_raw:
        return None

    dosage_form = normalize_dosage_form(pd.get("dosage_forms") or pd.get("product_form") or "", raw_name)
    pack_num = str(pd.get("pack_size") or "").strip()
    pack_form = str(pd.get("pack_form") or "").strip()
    pack_raw = f"{pack_num} {pack_form}".strip() if (pack_num or pack_form) else ""
    pack_size = normalize_pack_size(pack_raw, dosage_form)
    brand_name = clean_brand_name(raw_name, dosage_form)
    if not brand_name:
        return None

    clinical = f"{brand_name} {pd.get('classifier_1') or ''} {pd.get('subcategory') or ''}"
    fallback = str(pd.get("disease_name") or "")
    cat = infer_suggested_category(clinical, fallback, dosage_form, comp_raw)

    return MedicineRecord(
        brand_name=brand_name,
        composition_raw=comp_raw,
        manufacturer=normalize_manufacturer(pd.get("manufacturer") or ""),
        dosage_form=dosage_form,
        pack_size=pack_size,
        suggested_category=cat,
        source="apollo",
        canonical_key=canon_key,
    )


def discover_medkart_urls(limit: int) -> list[str]:
    sms = [
        u
        for u in fetch_sitemap_locs("https://www.medkart.in/sitemap.xml")
        if "/products/product-" in u
    ]
    all_meds: list[str] = []
    for locs in fetch_many_sitemaps(sms):
        all_meds.extend(u for u in locs if "/order-medicine/" in u)
    return prioritize_household_urls(all_meds, limit)


def parse_medkart(url: str, html: str) -> Optional[MedicineRecord]:
    prod = next((b for b in extract_ld_blocks(html) if b.get("@type") == "Product"), None)
    if not prod:
        return None

    raw_name = prod.get("proprietaryName") or prod.get("name") or ""
    comp_source = prod.get("nonProprietaryName") or ""
    comp_raw, canon_key = normalize_composition(comp_source)
    if not comp_raw:
        return None

    dosage_form = normalize_dosage_form(prod.get("dosageForm") or "", raw_name)
    drug_unit = prod.get("drugUnit")
    pack_size = normalize_pack_size(str(drug_unit) if drug_unit else "", dosage_form)
    brand_name = clean_brand_name(raw_name, dosage_form)
    if not brand_name:
        return None

    mfg_obj = prod.get("manufacturer")
    mfg = mfg_obj.get("name", "") if isinstance(mfg_obj, dict) else str(mfg_obj or "")

    og_desc_m = re.search(r'property=["\']og:description["\'][^>]*content=["\']([^"\']*)', html)
    desc_hint = og_desc_m.group(1) if og_desc_m else (prod.get("description") or "")
    cat = infer_suggested_category(brand_name, desc_hint, dosage_form, comp_raw)

    return MedicineRecord(
        brand_name=brand_name,
        composition_raw=comp_raw,
        manufacturer=normalize_manufacturer(mfg),
        dosage_form=dosage_form,
        pack_size=pack_size,
        suggested_category=cat,
        source="medkart",
        canonical_key=canon_key,
    )


def discover_zeelab_urls(limit: int) -> list[str]:
    locs = [u for u in fetch_sitemap_locs("https://zeelabpharmacy.com/products_sitemap.xml") if "/product/" in u]
    return prioritize_household_urls(locs, limit)


def parse_zeelab(url: str, html: str) -> Optional[MedicineRecord]:
    prod = next((b for b in extract_ld_blocks(html) if b.get("@type") == "Product"), None)
    ld_name = (prod or {}).get("name") or ""
    parts = [p.strip() for p in ld_name.split("|")]
    raw_brand = parts[0] if parts else ""
    pack_raw = parts[2] if len(parts) >= 3 else ""

    if not raw_brand:
        h1_m = re.search(r"<h1[^>]*>(.*?)</h1>", html, re.S)
        raw_brand = strip_tags(h1_m.group(1)).split("|")[0].strip() if h1_m else ""

    comp_source = ""
    comp_attr = re.search(r'class="[^"]*composition-text[^"]*"[^>]*data-full-text="([^"]+)"|data-full-text="([^"]+)"[^>]*class="[^"]*composition-text[^"]*"', html)
    if comp_attr:
        comp_source = html_lib.unescape(next((g for g in comp_attr.groups() if g), ""))
    if not comp_source:
        comp_inner = re.search(r'class="[^"]*composition-text[^"]*"[^>]*>(.*?)</p>', html, re.S)
        if comp_inner:
            comp_source = strip_tags(comp_inner.group(1))
    if not comp_source:
        salt_m = re.search(r'modaltextsalt[^>]*>(.*?)</div>', html, re.S)
        comp_source = strip_tags(salt_m.group(1)) if salt_m else ""
    comp_source = re.sub(r"^Composition:\s*", "", comp_source, flags=re.I)

    comp_raw, canon_key = normalize_composition(comp_source)
    if not comp_raw:
        return None

    mfg_m = re.search(r"Manufacturer\s*/\s*Marketer:\s*</[^>]+>\s*</div>\s*<[^>]+>(.*?)</", html, re.S | re.I)
    mfg = strip_tags(mfg_m.group(1)) if mfg_m else "Zeelab Pharmacy Pvt Ltd"

    dosage_form = normalize_dosage_form(ld_name, pack_raw)
    brand_name = clean_brand_name(raw_brand, dosage_form)
    if not brand_name:
        return None

    desc = (prod or {}).get("description") or ""
    cat = infer_suggested_category(ld_name, desc, dosage_form, comp_raw)

    return MedicineRecord(
        brand_name=brand_name,
        composition_raw=comp_raw,
        manufacturer=normalize_manufacturer(mfg),
        dosage_form=dosage_form,
        pack_size=normalize_pack_size(pack_raw, dosage_form),
        suggested_category=cat,
        source="zeelab",
        canonical_key=canon_key,
    )


SITE_ADAPTERS: dict[str, tuple[Callable[[int], list[str]], Callable[[str, str], Optional[MedicineRecord]]]] = {
    "1mg": (discover_1mg_urls, parse_1mg),
    "practo": (discover_practo_urls, parse_practo),
    "pharmeasy": (discover_pharmeasy_urls, parse_pharmeasy),
    "apollo": (discover_apollo_urls, parse_apollo),
    "medkart": (discover_medkart_urls, parse_medkart),
    "zeelab": (discover_zeelab_urls, parse_zeelab),
}


def merge_record(existing: MedicineRecord, incoming: MedicineRecord) -> None:
    """Enrich an existing record with missing metadata from another site."""
    if not existing.manufacturer and incoming.manufacturer:
        existing.manufacturer = incoming.manufacturer
    if not existing.pack_size and incoming.pack_size:
        existing.pack_size = incoming.pack_size
    if existing.dosage_form in ("", "Other") and incoming.dosage_form not in ("", "Other"):
        existing.dosage_form = incoming.dosage_form
    if existing.suggested_category == "Other" and incoming.suggested_category != "Other":
        existing.suggested_category = incoming.suggested_category
    if not existing.barcode and incoming.barcode:
        existing.barcode = incoming.barcode
    existing.sources.update(incoming.sources)


# Per-site polite pacing defaults (gentle concurrency on rate-limited APIs/CDNs)
SITE_PACING: dict[str, tuple[int, float, int]] = {
    "1mg": (5, 0.04, 1),
    "practo": (4, 0.06, 1),
    "pharmeasy": (1, 0.40, 6),  # sequential gentle requests prevent PharmEasy socket resets
    "apollo": (2, 0.40, 3),
    "medkart": (5, 0.04, 1),
    "zeelab": (5, 0.04, 1),
}


def scrape_site(
    site_name: str,
    target_per_site: int,
    workers_per_site: int,
    min_delay: float,
) -> tuple[list[MedicineRecord], dict[str, int]]:
    """Scrape up to `target_per_site` URLs from one site politely."""
    discover_fn, parse_fn = SITE_ADAPTERS[site_name]
    site_workers, site_delay, divisor = SITE_PACING.get(site_name, (workers_per_site, min_delay, 1))
    eff_workers = min(workers_per_site, site_workers)
    eff_delay = max(min_delay, site_delay)
    eff_target = max(10, target_per_site // divisor) if target_per_site > 30 else target_per_site

    stats = {"discovered": 0, "fetched": 0, "parsed": 0, "errors": 0, "blocked": 0}
    try:
        urls = discover_fn(eff_target)
    except Exception as exc:
        print(f"[{site_name}] sitemap discovery failed: {exc}", file=sys.stderr)
        return [], stats

    stats["discovered"] = len(urls)
    records: list[MedicineRecord] = []
    stop_event = threading.Event()
    lock = threading.Lock()

    def worker(url: str) -> None:
        if stop_event.is_set():
            return
        if eff_delay > 0:
            time.sleep(eff_delay + random.uniform(0.0, eff_delay * 0.5))
        try:
            body = fetch_text(url)
        except BlockedError as exc:
            with lock:
                stats["blocked"] += 1
                if stats["blocked"] >= 3 and not stop_event.is_set():
                    print(f"[{site_name}] backing off after {stats['blocked']} blocks: {exc}", file=sys.stderr)
                    stop_event.set()
            return
        except Exception:
            with lock:
                stats["errors"] += 1
            return

        rec = None
        try:
            rec = parse_fn(url, body)
        except Exception:
            rec = None

        with lock:
            stats["fetched"] += 1
            if rec:
                rec.sources.add(site_name)
                records.append(rec)
                stats["parsed"] += 1

    with concurrent.futures.ThreadPoolExecutor(max_workers=eff_workers) as pool:
        pool.map(worker, urls)

    print(
        f"[{site_name}] discovered={stats['discovered']} fetched={stats['fetched']} parsed={stats['parsed']} errors={stats['errors']} blocked={stats['blocked']}",
        file=sys.stderr,
    )
    return records, stats


def write_catalog_csv(path: str, records: Iterable[MedicineRecord]) -> int:
    """Write sorted, deduplicated catalog entries in medicine_tracker's 7-column format."""
    os.makedirs(os.path.dirname(os.path.abspath(path)), exist_ok=True)
    sorted_rows = sorted(records, key=lambda r: (r.brand_name.lower(), r.composition_raw.lower()))
    count = 0
    with open(path, "w", encoding="utf-8", newline="") as f:
        writer = csv.writer(f)
        writer.writerow(CANONICAL_HEADERS)
        for rec in sorted_rows:
            writer.writerow(
                [
                    rec.brand_name,
                    rec.composition_raw,
                    rec.manufacturer,
                    rec.dosage_form,
                    rec.pack_size,
                    rec.suggested_category,
                    rec.barcode,
                ]
            )
            count += 1
    return count


def main() -> int:
    parser = argparse.ArgumentParser(description="Scrape multi-site Indian medicine CSV catalog")
    parser.add_argument(
        "--sites",
        default=",".join(SITE_ADAPTERS.keys()),
        help="Comma-separated list of sites to scrape",
    )
    parser.add_argument("--per-site", type=int, default=650, help="Target URLs per site")
    parser.add_argument("--workers", type=int, default=4, help="Concurrent HTTP workers per site")
    parser.add_argument("--delay", type=float, default=0.06, help="Base delay seconds per worker")
    parser.add_argument(
        "--out",
        default=os.path.join(os.path.dirname(__file__), "..", "catalog", "indian_medicines_catalog.csv"),
        help="Output CSV path",
    )
    args = parser.parse_args()

    selected = [s.strip() for s in args.sites.split(",") if s.strip() in SITE_ADAPTERS]
    if not selected:
        print("No valid sites selected.", file=sys.stderr)
        return 1

    all_records: list[MedicineRecord] = []
    with concurrent.futures.ThreadPoolExecutor(max_workers=len(selected)) as site_pool:
        futures = {
            site_pool.submit(scrape_site, s, args.per_site, args.workers, args.delay): s
            for s in selected
        }
        for fut in concurrent.futures.as_completed(futures):
            recs, _ = fut.result()
            all_records.extend(recs)

    dedup: dict[str, MedicineRecord] = {}
    for rec in all_records:
        key = rec.dedup_key()
        if key in dedup:
            merge_record(dedup[key], rec)
        else:
            dedup[key] = rec

    written = write_catalog_csv(args.out, dedup.values())

    cat_counts: dict[str, int] = {}
    src_counts: dict[str, int] = {}
    for rec in dedup.values():
        cat_counts[rec.suggested_category] = cat_counts.get(rec.suggested_category, 0) + 1
        for src in rec.sources:
            src_counts[src] = src_counts.get(src, 0) + 1

    print(f"\nWrote {written} unique medicines to {os.path.abspath(args.out)}", file=sys.stderr)
    print(f"By source: {dict(sorted(src_counts.items()))}", file=sys.stderr)
    print(f"By category: {dict(sorted(cat_counts.items(), key=lambda kv: -kv[1]))}", file=sys.stderr)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
