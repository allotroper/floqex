export default function NodeID({ id }: { id: string }) {
  return <span className="he-node-id">ID <code title={id}>{id}</code></span>
}
