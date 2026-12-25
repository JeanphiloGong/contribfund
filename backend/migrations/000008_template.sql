ALTER TABLE project_contracts ADD COLUMN template text NOT NULL DEFAULT 'corporate'
 CHECK (template IN ('corporate','cooperative','dao'));
