<?php

namespace App\Sheets;

class Columns
{
    protected function columns(): array
    {
        return ['id'];
    }

    protected function headings(): array
    {
        return ['Id'];
    }

    public function export(): void
    {
        foreach ($this->columns() as $column) {
        }
        foreach ($this->headings() as $heading) {
        }
    }
}
