import { ArrowDown, ArrowUp, ArrowUpDown } from "lucide-react"
import { TableHead } from "@/components/ui/table"
import { cn } from "@/lib/utils"

export function SortableHeader<K extends string>({
  label,
  field,
  activeField,
  dir,
  onToggle,
  align = "right",
}: {
  label: string
  field: K
  activeField: K
  dir: "asc" | "desc"
  onToggle: (field: K) => void
  align?: "left" | "right"
}) {
  const isActive = activeField === field
  return (
    <TableHead className={cn(align === "right" ? "text-right" : "text-left")}>
      <button
        type="button"
        onClick={() => onToggle(field)}
        className={cn(
          "inline-flex items-center gap-1 text-xs font-medium text-muted-foreground transition-colors hover:text-foreground",
          isActive && "text-foreground"
        )}
      >
        <span>{label}</span>
        {isActive ? (
          dir === "desc" ? (
            <ArrowDown className="size-3" />
          ) : (
            <ArrowUp className="size-3" />
          )
        ) : (
          <ArrowUpDown className="size-3 opacity-45" />
        )}
      </button>
    </TableHead>
  )
}
