-- Numbers of new rows start at 1001. Some tests write "id": 1 for a thing that is not there. On one database for all of
-- the tests number 1 is long in use by something else; on a new one, with a few tests, it would be the very row the test
-- has just made (TestDeskCreditOverHTTP: guest 1 is the guest at the table; tg_listing_test.go: video 1).
-- Not the accounts (users): the tests of internal/app act as staff number 1, which has to be there. Nor the
-- numbers that start somewhere else by design (store_no at 10001).
DO $$
DECLARE s oid;
BEGIN
  FOR s IN SELECT c.oid FROM pg_class c JOIN pg_sequence q ON q.seqrelid = c.oid AND q.seqstart = 1
    JOIN pg_depend d ON d.objid = c.oid AND d.deptype IN ('a', 'i') AND d.refobjsubid > 0
    WHERE c.relkind = 'S' AND c.relnamespace = 'public'::regnamespace AND d.refobjid <> 'users'::regclass
  LOOP
    PERFORM setval(s::regclass, greatest(coalesce(pg_sequence_last_value(s::regclass), 0), 1000));
  END LOOP;
END $$;
