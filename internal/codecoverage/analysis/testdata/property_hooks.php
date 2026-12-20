<?php
class Hooks
{
    public function __construct(
        /** promoted doc */
        public readonly int $a,
        #[\SensitiveParameter] private ?string $b = null,
        protected private(set) string $c = '',
    ) {}

    public string $name {
        get => $this->name ?? 'x';
        set(string $value) {
            // in hook
            $this->name = $value ? $value : 'y';
        }
    }

    public array $list = [] {
        get {
            return $this->list;
        }
    }
}
$c = clone($x, ['a' => 1]);
$r = $x |> strtoupper(...) |> trim(...);
$f = strlen(...);
