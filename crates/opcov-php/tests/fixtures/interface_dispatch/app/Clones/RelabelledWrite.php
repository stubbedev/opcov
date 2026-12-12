<?php

namespace App\Clones;

final class RelabelledWrite
{
    public function __construct(
        private readonly Disk $volume,
        private readonly string $label = 'plain',
    ) {
    }

    public function __clone()
    {
        $this->label = 'copy';
    }

    public function relabelled(): self
    {
        return clone($this, ['label' => 'cloned']);
    }

    public function handle(): ?string
    {
        return $this->volume->write($this->label);
    }
}
