export const scale = 1_000_000n;
export function quantity(input: string) {
  if (!/^(0|[1-9]\d*)(\.\d{1,6})?$/.test(input)) return 0n;
  const [whole, fraction = ""] = input.split(".");
  return BigInt(whole) * scale + BigInt(fraction.padEnd(6, "0"));
}
export function cost(amount: bigint, price: bigint) {
  return (amount * price + scale - 1n) / scale;
}
export function maximum(left: bigint, price: bigint, balance?: bigint) {
  if (price === 0n) return 0n;
  if (balance === undefined) return left;
  const limit = (balance * scale) / price;
  return limit < left ? limit : left;
}
