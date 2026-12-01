<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    private const INDEXED = ['batches', 'folders'];

    private const NOTES = [
        'files' => ['note'],
    ];

    public function up(): void
    {
        if ($this->skipped()) {
            return;
        }

        foreach (self::INDEXED as $name) {
            $this->index($name);
        }

        $tables = ['categories', 'people'];
        foreach ($tables as $table) {
            Schema::table($table, function (Blueprint $blueprint) {
                $blueprint->index('id');
            });
        }

        foreach (self::NOTES as $table => $columns) {
            foreach ($columns as $column) {
                if ($this->skipped()) {
                    DB::statement("ALTER TABLE `{$table}` ADD COLUMN `{$column}` TEXT NULL");
                }
            }
        }

        DB::statement('INSERT INTO batches SELECT * FROM batches_old WHERE note = "' . addslashes('old') . '"');

        Schema::create(config('audit.table', 'audits'), function (Blueprint $table) {
            $table->id();
        });

        Schema::connection('reporting')->create('reports', function (Blueprint $table) {
            $table->id();
        });

        $reporting = DB::connection('reporting');
        $reporting->table('reports')->delete();
    }

    private function skipped(): bool
    {
        return DB::table('settings')->where('key', 'skip')->exists();
    }

    private function index(string $table): void
    {
        DB::statement(sprintf('ALTER TABLE %s ADD INDEX %s_id_index (id), ALGORITHM=INPLACE, LOCK=NONE', $table, $table));
        DB::statement("ANALYZE TABLE {$table}");
    }
};
