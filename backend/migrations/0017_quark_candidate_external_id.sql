-- Customer workbooks also match external IDs without knowing the account nature.
CREATE INDEX quark_auth_platform_external_id ON quark_authorizations(platform, external_id);
