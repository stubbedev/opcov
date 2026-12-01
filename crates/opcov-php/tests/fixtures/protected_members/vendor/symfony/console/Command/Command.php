<?php

namespace Symfony\Component\Console\Command;

class Command
{
    private string $description = '';

    public function __construct(?string $name = null)
    {
    }

    public function setDescription(string $description): static
    {
        $this->description = $description;

        return $this;
    }

    public function setHelp(string $help): static
    {
        return $this;
    }

    public function setHidden(bool $hidden = true): static
    {
        return $this;
    }

    public function setAliases(iterable $aliases): static
    {
        return $this;
    }
}
