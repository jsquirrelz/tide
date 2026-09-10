-- Disposable component fixture, not a production migration or service API.
CREATE TABLE dispatch_grant (
    issuer text NOT NULL,
    dispatch text NOT NULL,
    grant_digest text NOT NULL,
    remaining integer NOT NULL CHECK (remaining >= 0),
    expires_at timestamptz NOT NULL,
    revoked boolean NOT NULL DEFAULT false,
    PRIMARY KEY (issuer, dispatch)
);

-- A caller that can decrement cannot register a missing grant or replenish it.
CREATE ROLE policy NOLOGIN;
GRANT SELECT ON dispatch_grant TO policy;
CREATE FUNCTION charge(p_dispatch text, p_grant text) RETURNS integer
LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, public AS $$
    WITH admitted AS (
        UPDATE public.dispatch_grant SET remaining = remaining - 1
        WHERE issuer = 'fixture-issuer' AND dispatch = p_dispatch
          AND grant_digest = p_grant AND remaining > 0 AND NOT revoked
          AND expires_at > clock_timestamp()
        RETURNING 1
    ) SELECT count(*)::integer FROM admitted;
$$;
REVOKE ALL ON FUNCTION charge(text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION charge(text, text) TO policy;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;

INSERT INTO dispatch_grant (issuer, dispatch, grant_digest, remaining, expires_at)
VALUES
    ('fixture-issuer', 'concurrent', 'approved', 2, clock_timestamp() + interval '5 minutes'),
    ('fixture-issuer', 'separate', 'approved', 2, clock_timestamp() + interval '5 minutes'),
    ('fixture-issuer', 'expired', 'approved', 2, clock_timestamp() - interval '1 second'),
    ('fixture-issuer', 'revoked', 'approved', 2, clock_timestamp() + interval '5 minutes');
UPDATE dispatch_grant SET revoked = true WHERE dispatch = 'revoked';
