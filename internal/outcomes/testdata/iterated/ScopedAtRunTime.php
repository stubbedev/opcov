<?php

namespace App\Overlaid;

use App\Models\File;
use Illuminate\Database\Eloquent\Model;

final class ScopedAtRunTime
{
    public function scope(Model $model): void
    {
        $model->addGlobalScope('aliased', static fn ($query) => $query->selectRaw('name as client_id'));
    }

    public function plucked(): int
    {
        foreach (File::query()->pluck('client_id') as $id) {
            if (is_numeric($id)) {
                return 1;
            }
        }
        return 0;
    }
}
