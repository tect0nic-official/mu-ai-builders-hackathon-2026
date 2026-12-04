import pg from "pg";

let pool: pg.Pool | undefined;

export function getPool(connectionString: string): pg.Pool {
  pool ??= new pg.Pool({ connectionString });
  return pool;
}

/** Runs fn in a tx with app.user_id set (tx-local) so Postgres RLS policies apply. */
export async function withUser<T>(
  p: pg.Pool,
  userId: string,
  fn: (client: pg.PoolClient) => Promise<T>,
): Promise<T> {
  const client = await p.connect();
  try {
    await client.query("BEGIN");
    await client.query("SELECT set_config('app.user_id', $1, true)", [userId]);
    const result = await fn(client);
    await client.query("COMMIT");
    return result;
  } catch (err) {
    await client.query("ROLLBACK");
    throw err;
  } finally {
    client.release();
  }
}
