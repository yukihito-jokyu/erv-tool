// Segmented は、どれか 1 つを選ぶボタンの並び（デザインの部品 st-seg）。選んでいるボタンに aria-pressed を付ける。
export function Segmented<T extends string>({
  label,
  options,
  value,
  onChange,
  className,
}: {
  label: string;
  options: ReadonlyArray<{ value: T; text: string }>;
  value: T;
  onChange: (value: T) => void;
  className: string;
}) {
  return (
    <fieldset className={`seg ${className}`} aria-label={label}>
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          aria-pressed={o.value === value}
          onClick={() => {
            onChange(o.value);
          }}
        >
          {o.text}
        </button>
      ))}
    </fieldset>
  );
}
