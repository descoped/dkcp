// The figure of the landing page: server-rendered SVG, coloured by the theme of the page (globals.css, "Figures").

/** A document of the example project, and whether the question selects it */
const documents = [
  { file: 'docs/api.md', intent: 'How do I call the Acme API?', selected: false },
  { file: 'docs/deploy.md', intent: 'How do I deploy a new version?', selected: false },
  { file: 'docs/rollback.md', intent: 'How do I return to the previous version?', selected: true },
]

/**
 * How a question becomes a document: an agent asks, dkcp reads the manifest, and one document is selected. It is
 * narrow, so that its text can be read on a phone without scrolling.
 */
export function SelectionFigure(): React.ReactElement {
  return (
    <svg className="fig" viewBox="0 0 440 420" role="img" aria-labelledby="fig-select-title fig-select-desc">
      <title id="fig-select-title">How dkcp selects a document for a question</title>
      <desc id="fig-select-desc">
        An AI agent asks how to undo a deployment. dkcp compares the question with the entries in knowledge.yaml. The
        entry for docs/rollback.md matches best, so the agent loads that document and not the other two.
      </desc>

      <rect className="fig-card" x={2} y={2} width={436} height={62} rx={8} />
      <text className="fig-text" x={18} y={26}>
        AI agent asks
      </text>
      <text className="fig-title" x={18} y={48}>
        How do I undo a deployment?
      </text>

      <path className="fig-edge" d="M220 64 V92" />
      <path className="fig-arrow" d="M215 87 l5 6 5 -6" />

      <rect className="fig-frame" x={2} y={95} width={436} height={246} rx={12} />
      <text className="fig-title" x={18} y={122}>
        knowledge.yaml
      </text>
      <text className="fig-text" x={422} y={122} textAnchor="end">
        searched by dkcp
      </text>
      {documents.map((document, i) => (
        <g key={document.file}>
          <rect
            className={document.selected ? 'fig-row-selected' : 'fig-row'}
            x={18}
            y={136 + i * 65}
            width={404}
            height={57}
            rx={6}
          />
          <text className="fig-title" x={32} y={160 + i * 65}>
            {document.file}
          </text>
          <text className="fig-text" x={32} y={180 + i * 65}>
            {document.intent}
          </text>
        </g>
      ))}

      <path className="fig-edge" d="M220 341 V369" />
      <path className="fig-arrow" d="M215 364 l5 6 5 -6" />
      <text className="fig-title" x={220} y={398} textAnchor="middle">
        The agent loads docs/rollback.md
      </text>
    </svg>
  )
}
