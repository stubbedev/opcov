<?php

use Illuminate\Database\Migrations\Migration;

return new class extends Migration
{
    public function up(): void
    {
        foreach ($this->rows() as $row) {
            echo $row->description;
        }
    }

    /**
     * @return iterable
     */
    private function rows()
    {
        return [];
    }
};
