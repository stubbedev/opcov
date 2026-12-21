<?php

namespace App\Loops;

abstract class Sheets
{
    /** @return non-empty-list<Row> */
    protected function rows(): array
    {
        return [new Row()];
    }

    /** @return list<Row> */
    protected function maybe(): array
    {
        return [];
    }

    public function sheetNames(): array
    {
        return ['a'];
    }
}
