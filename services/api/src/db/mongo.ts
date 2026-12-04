import mongoose from "mongoose";

export async function connectMongo(uri: string): Promise<typeof mongoose> {
  return mongoose.connect(uri);
}

export const mongoReady = (): boolean => mongoose.connection.readyState === 1;
