<?php

namespace Spatie\LaravelData\Concerns;

trait AppendableData
{
    protected array $_additional = [];

    public function with(): array
    {
        return [];
    }

    public function additional(array $additional): static
    {
        $this->_additional = array_merge($this->_additional, $additional);

        return $this;
    }
}
