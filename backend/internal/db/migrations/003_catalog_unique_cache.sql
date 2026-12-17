PRAGMA foreign_keys = ON;

DELETE FROM catalog_drugs
WHERE id NOT IN (
    SELECT MIN(id)
    FROM catalog_drugs
    GROUP BY LOWER(brand_name), LOWER(composition_raw)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_catalog_brand_comp
    ON catalog_drugs(LOWER(brand_name), LOWER(composition_raw));

INSERT INTO catalog_drugs_fts(catalog_drugs_fts) VALUES('rebuild');
