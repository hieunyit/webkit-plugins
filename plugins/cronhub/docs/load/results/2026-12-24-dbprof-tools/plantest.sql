CREATE EXTENSION pg_stat_statements;
CREATE TABLE t(id int primary key, v int);
INSERT INTO t SELECT g, g FROM generate_series(1,100) g;
CREATE FUNCTION f_plain(x int) RETURNS int LANGUAGE plpgsql AS $$ DECLARE r int; BEGIN SELECT v INTO r FROM t WHERE id = x; RETURN r; END $$;
CREATE FUNCTION f_def(x int) RETURNS int LANGUAGE plpgsql SECURITY DEFINER SET search_path = public AS $$ DECLARE r int; BEGIN SELECT v INTO r FROM t WHERE id = x; RETURN r; END $$;
SELECT pg_stat_statements_reset();
SELECT f_plain(i) FROM generate_series(1,1) i; -- warm
\timing off
DO $$ BEGIN FOR i IN 1..50 LOOP PERFORM f_plain(i); END LOOP; END $$;
SELECT 'plain', calls, plans, left(query,60) FROM pg_stat_statements WHERE query LIKE '%FROM t WHERE id%' ;
SELECT pg_stat_statements_reset();
DO $$ BEGIN FOR i IN 1..50 LOOP PERFORM f_def(i); END LOOP; END $$;
SELECT 'definer+set search_path', calls, plans, left(query,60) FROM pg_stat_statements WHERE query LIKE '%FROM t WHERE id%';
