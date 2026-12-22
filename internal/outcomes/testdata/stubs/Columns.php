<?php

namespace App\Overlaid;

use App\Models\File;
use Illuminate\Database\Eloquent\Attributes\ScopedBy;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Database\Eloquent\Model;

final class Columns
{
    private const string OWNER = 'files.owner_id';

    public function plain(string $name): int
    {
        foreach (Plain::query()->orderBy('id')->pluck('client_id') as $plainId) {
            if (is_numeric($plainId)) {
                return 1;
            }
        }
        return 0;
    }

    public function observed(string $name): int
    {
        foreach (Observed::query()->orderBy('id')->pluck('client_id') as $observedId) {
            if (is_numeric($observedId)) {
                return 1;
            }
        }
        return 0;
    }

    public function globallyScoped(string $name): int
    {
        foreach (GloballyScoped::query()->orderBy('id')->pluck('client_id') as $globallyScopedId) {
            if (is_numeric($globallyScopedId)) {
                return 1;
            }
        }
        return 0;
    }

    public function scopedFromOutside(string $name): int
    {
        foreach (ScopedFromOutside::query()->orderBy('id')->pluck('client_id') as $scopedFromOutsideId) {
            if (is_numeric($scopedFromOutsideId)) {
                return 1;
            }
        }
        return 0;
    }

    public function texted(string $name): int
    {
        foreach (Texted::query()->orderBy('id')->pluck('client_id') as $textedId) {
            if (is_numeric($textedId)) {
                return 1;
            }
        }
        return 0;
    }

    public function accessed(string $name): int
    {
        foreach (Accessed::query()->orderBy('id')->pluck('client_id') as $accessedId) {
            if (is_numeric($accessedId)) {
                return 1;
            }
        }
        return 0;
    }

    public function connected(string $name): int
    {
        foreach (Connected::query()->orderBy('id')->pluck('client_id') as $connectedId) {
            if (is_numeric($connectedId)) {
                return 1;
            }
        }
        return 0;
    }

    public function rebuilt(string $name): int
    {
        foreach (Rebuilt::query()->orderBy('id')->pluck('client_id') as $rebuiltId) {
            if (is_numeric($rebuiltId)) {
                return 1;
            }
        }
        return 0;
    }

    public function renamed(string $name): int
    {
        foreach (Renamed::query()->orderBy('id')->pluck('client_id') as $renamedId) {
            if (is_numeric($renamedId)) {
                return 1;
            }
        }
        return 0;
    }

    public function constructed(string $name): int
    {
        foreach (Constructed::query()->orderBy('id')->pluck('client_id') as $constructedId) {
            if (is_numeric($constructedId)) {
                return 1;
            }
        }
        return 0;
    }

    public function ordered(string $name): int
    {
        foreach (Ordered::query()->orderBy('id')->pluck('client_id') as $orderedId) {
            if (is_numeric($orderedId)) {
                return 1;
            }
        }
        return 0;
    }

    public function initialized(string $name): int
    {
        foreach (Initialized::query()->orderBy('id')->pluck('client_id') as $initializedId) {
            if (is_numeric($initializedId)) {
                return 1;
            }
        }
        return 0;
    }

    public function dated(string $name): int
    {
        foreach (Dated::query()->orderBy('id')->pluck('client_id') as $datedId) {
            if (is_numeric($datedId)) {
                return 1;
            }
        }
        return 0;
    }

    public function attributed(string $name): int
    {
        foreach (Attributed::query()->pluck('client_id') as $attributedId) {
            if (is_numeric($attributedId)) {
                return 1;
            }
        }
        return 0;
    }

    public function constant(string $name): int
    {
        foreach (File::query()->whereIn('id', [1])->pluck(self::OWNER, 'id') as $constantId) {
            if (is_numeric($constantId)) {
                return 1;
            }
        }
        return 0;
    }

    public function dynamic(string $name): int
    {
        foreach (File::query()->pluck($name) as $dynamicId) {
            if (is_numeric($dynamicId)) {
                return 1;
            }
        }
        return 0;
    }

    public function dynamicCall(string $name): int
    {
        foreach (File::query()->$name()->pluck('client_id') as $dynamicCallId) {
            if (is_numeric($dynamicCallId)) {
                return 1;
            }
        }
        return 0;
    }

    public function joined(string $name): int
    {
        foreach (File::query()->join('clients', 'clients.id', '=', 'files.client_id')->pluck('client_id') as $joinedId) {
            if (is_numeric($joinedId)) {
                return 1;
            }
        }
        return 0;
    }

    public function wildcard(string $name): int
    {
        foreach (File::query()->select(['*'])->pluck('client_id') as $wildcardId) {
            if (is_numeric($wildcardId)) {
                return 1;
            }
        }
        return 0;
    }

    public function foreignWildcard(string $name): int
    {
        foreach (File::query()->select(['files.client_id', 'clients.*'])->pluck('client_id') as $foreignWildcardId) {
            if (is_numeric($foreignWildcardId)) {
                return 1;
            }
        }
        return 0;
    }

    public function keyed(string $name): int
    {
        foreach (File::query()->select(['client_id' => 'name'])->pluck('client_id') as $keyedId) {
            if (is_numeric($keyedId)) {
                return 1;
            }
        }
        return 0;
    }
}

trait Initializes
{
    public function initializeInitializes(): void
    {
        $this->table = 'archived_files';
    }
}

#[ScopedBy(Aliasing::class)]
final class Attributed extends Model
{
    protected $table = 'files';
}

final class Aliasing
{
    public function register(): void
    {
        ScopedFromOutside::addGlobalScope('aliased', static fn (Builder $query) => $query->selectRaw('name as client_id'));
    }
}

final class Plain extends Model
{
    protected $table = 'files';
}

final class Observed extends Model
{
    protected $table = 'files';

    protected static function booted(): void
    {
        static::creating(static fn (): bool => true);
    }
}

final class GloballyScoped extends Model
{
    protected $table = 'files';

    protected static function booted(): void
    {
        static::addGlobalScope('aliased', static fn (Builder $query) => $query->selectRaw('name as client_id'));
    }
}

final class ScopedFromOutside extends Model
{
    protected $table = 'files';
}

final class Texted extends Model
{
    protected $table = 'files';

    protected $casts = ['client_id' => 'array'];
}

final class Accessed extends Model
{
    protected $table = 'files';

    public function getClientIdAttribute(mixed $value): string
    {
        return 'client ' . $value;
    }
}

final class Connected extends Model
{
    protected $table = 'files';

    protected $connection = 'archive';
}

final class Rebuilt extends Model
{
    protected $table = 'files';

    public function newQuery(): Builder
    {
        return parent::newQuery()->selectRaw('name as client_id');
    }
}

final class Renamed extends Model
{
    protected $table = 'files';

    public function getTable(): string
    {
        return 'archived_files';
    }
}

class Constructed extends Model
{
    protected $table = 'files';

    public function __construct()
    {
        $this->table = 'archived_files';
    }
}

final class Ordered extends Model
{
    protected $table = 'files';

    public function scopeOrderBy(Builder $query, string $column): Builder
    {
        return $query->selectRaw('name as client_id');
    }
}

final class Initialized extends Model
{
    protected $table = 'files';

    use Initializes;
}

final class Dated extends Model
{
    protected $table = 'files';

    public const CREATED_AT = 'client_id';

    public function getCreatedAtColumn(): string
    {
        return self::CREATED_AT;
    }
}
