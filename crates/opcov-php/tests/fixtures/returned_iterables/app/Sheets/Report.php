<?php

namespace App\Sheets;

abstract class Report
{
    abstract protected function sections(): array;

    public function render(): void
    {
        foreach ($this->sections() as $section) {
        }
        foreach ($this->undefined() as $undefined) {
        }
    }
}
