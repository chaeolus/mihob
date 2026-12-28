import { NumberField as NumberFieldPrimitive } from "@base-ui/react/number-field"
import { cn } from "cn"
import { Minus, Plus } from "lucide-react"
import type * as React from "react"

export interface NumberInputProps {
  id?: string
  name?: string
  value?: number | string | null
  defaultValue?: number
  onChange?: (value: number | string) => void
  onValueChange?: (value: number | null) => void
  onBlur?: React.FocusEventHandler<HTMLInputElement>
  min?: number
  max?: number
  step?: number | "any"
  smallStep?: number
  largeStep?: number
  disabled?: boolean
  readOnly?: boolean
  required?: boolean
  placeholder?: string
  unit?: string
  size?: "default" | "sm"
  className?: string
  inputClassName?: string
  "aria-invalid"?: boolean | "true" | "false"
  "aria-describedby"?: string
  "aria-label"?: string
}

function parseNumericValue(value: number | string | null | undefined): number | null | undefined {
  if (value === undefined) return undefined
  if (value === null || value === "") return null
  const num = typeof value === "number" ? value : Number(value)
  return Number.isFinite(num) ? num : null
}

function NumberInput({
  id,
  name,
  value,
  defaultValue,
  onChange,
  onValueChange,
  onBlur,
  min,
  max,
  step = 1,
  smallStep,
  largeStep,
  disabled,
  readOnly,
  required,
  placeholder,
  unit,
  size = "default",
  className,
  inputClassName,
  "aria-invalid": ariaInvalid,
  "aria-describedby": ariaDescribedBy,
  "aria-label": ariaLabel,
}: NumberInputProps) {
  const numericValue = parseNumericValue(value)

  return (
    <NumberFieldPrimitive.Root
      id={id}
      name={name}
      value={numericValue}
      defaultValue={defaultValue}
      onValueChange={(next) => {
        onValueChange?.(next)
        onChange?.(next === null ? "" : next)
      }}
      min={min}
      max={max}
      step={step}
      smallStep={smallStep}
      largeStep={largeStep}
      disabled={disabled}
      readOnly={readOnly}
      required={required}
      className={cn("w-full", className)}
    >
      <NumberFieldPrimitive.Group
        data-slot="number-field-group"
        aria-invalid={ariaInvalid}
        className={cn(
          "flex w-full items-center overflow-hidden rounded-lg border border-muted-foreground/30 bg-background/80 shadow-2xs transition-colors focus-within:border-ring focus-within:ring-3 focus-within:ring-ring/50 hover:border-muted-foreground/50 aria-invalid:border-destructive aria-invalid:ring-3 aria-invalid:ring-destructive/20 data-disabled:pointer-events-none data-disabled:cursor-not-allowed data-disabled:bg-input/50 data-disabled:opacity-50 dark:border-muted-foreground/35 dark:bg-background/50 dark:hover:border-muted-foreground/55 dark:data-disabled:bg-input/80 dark:aria-invalid:border-destructive/50 dark:aria-invalid:ring-destructive/40",
          size === "sm" ? "h-7" : "h-8"
        )}
      >
        <NumberFieldPrimitive.Decrement
          data-slot="number-field-decrement"
          className={cn(
            "flex shrink-0 items-center justify-center border-r border-border/70 text-muted-foreground transition-colors select-none hover:bg-muted/60 hover:text-foreground disabled:pointer-events-none disabled:opacity-40",
            size === "sm" ? "h-full w-6" : "h-full w-7"
          )}
        >
          <Minus className="size-3" />
        </NumberFieldPrimitive.Decrement>

        <div className="relative flex min-w-0 flex-1 items-center">
          <NumberFieldPrimitive.Input
            data-slot="number-field-input"
            onBlur={onBlur}
            placeholder={placeholder}
            aria-invalid={ariaInvalid}
            aria-describedby={ariaDescribedBy}
            aria-label={ariaLabel}
            className={cn(
              "h-full w-full min-w-0 bg-transparent px-2 text-center text-sm tabular-nums outline-none placeholder:text-muted-foreground [appearance:textfield] [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none",
              size === "sm" && "text-xs",
              unit && "pr-8",
              inputClassName
            )}
          />
          {unit && (
            <span className="pointer-events-none absolute right-2 text-[11px] text-muted-foreground select-none">
              {unit}
            </span>
          )}
        </div>

        <NumberFieldPrimitive.Increment
          data-slot="number-field-increment"
          className={cn(
            "flex shrink-0 items-center justify-center border-l border-border/70 text-muted-foreground transition-colors select-none hover:bg-muted/60 hover:text-foreground disabled:pointer-events-none disabled:opacity-40",
            size === "sm" ? "h-full w-6" : "h-full w-7"
          )}
        >
          <Plus className="size-3" />
        </NumberFieldPrimitive.Increment>
      </NumberFieldPrimitive.Group>
    </NumberFieldPrimitive.Root>
  )
}

export { NumberInput }
