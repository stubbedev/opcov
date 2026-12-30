package laravel

import "github.com/stubbedev/phpkit/plugins/laravel/discovery"

const (
	classApplication     = `Illuminate\Foundation\Application`
	classContainer       = `Illuminate\Container\Container`
	classContainerContr  = `Illuminate\Contracts\Container\Container`
	classAppFacade       = `Illuminate\Support\Facades\App`
	classModel           = `Illuminate\Database\Eloquent\Model`
	classEloquentBuilder = `Illuminate\Database\Eloquent\Builder`
	classEloquentCollect = `Illuminate\Database\Eloquent\Collection`
	classCollectedBy     = `Illuminate\Database\Eloquent\Attributes\CollectedBy`
	classHasCollection   = `Illuminate\Database\Eloquent\HasCollection`
	classEnumerable      = `Illuminate\Support\Enumerable`
	classArrayObject     = `Illuminate\Database\Eloquent\Casts\ArrayObject`
	classStringable      = `Illuminate\Support\Stringable`
	classCarbon          = `Carbon\Carbon`
	classCarbonImmutable = `Carbon\CarbonImmutable`
	classAttribute       = `Illuminate\Database\Eloquent\Casts\Attribute`
	classCastsAttributes = `Illuminate\Contracts\Database\Eloquent\CastsAttributes`
	classCastsInbound    = `Illuminate\Contracts\Database\Eloquent\CastsInboundAttributes`
	classCastable        = `Illuminate\Contracts\Database\Eloquent\Castable`
	classRelation        = `Illuminate\Database\Eloquent\Relations\Relation`
	classBelongsTo       = `Illuminate\Database\Eloquent\Relations\BelongsTo`
	classHasOne          = `Illuminate\Database\Eloquent\Relations\HasOne`
	classMorphOne        = `Illuminate\Database\Eloquent\Relations\MorphOne`
	classHasOneThrough   = `Illuminate\Database\Eloquent\Relations\HasOneThrough`
	classHasMany         = `Illuminate\Database\Eloquent\Relations\HasMany`
	classMorphMany       = `Illuminate\Database\Eloquent\Relations\MorphMany`
	classBelongsToMany   = `Illuminate\Database\Eloquent\Relations\BelongsToMany`
	classHasManyThrough  = `Illuminate\Database\Eloquent\Relations\HasManyThrough`
	classMorphTo         = `Illuminate\Database\Eloquent\Relations\MorphTo`
	classMorphToMany     = `Illuminate\Database\Eloquent\Relations\MorphToMany`
	classGuard           = `Illuminate\Contracts\Auth\Guard`
	classStatefulGuard   = `Illuminate\Contracts\Auth\StatefulGuard`
	classAuthFactory     = `Illuminate\Contracts\Auth\Factory`
	classAuthFacade      = `Illuminate\Support\Facades\Auth`
	classRequest         = `Illuminate\Http\Request`
	classFilesystem      = `Illuminate\Contracts\Filesystem\Filesystem`
	classCloud           = `Illuminate\Contracts\Filesystem\Cloud`
	classFilesystemAdapt = `Illuminate\Filesystem\FilesystemAdapter`
	classFactory         = `Illuminate\Database\Eloquent\Factories\Factory`
	classHasFactory      = `Illuminate\Database\Eloquent\Factories\HasFactory`
	classUseFactory      = `Illuminate\Database\Eloquent\Attributes\UseFactory`
	classUseBuilder      = `Illuminate\Database\Eloquent\Attributes\UseEloquentBuilder`
	classHasBuilder      = `Illuminate\Database\Eloquent\HasBuilder`
	classScope           = `Illuminate\Database\Eloquent\Attributes\Scope`
	classQueryBuilder    = `Illuminate\Database\Query\Builder`
	classJoinClause      = `Illuminate\Database\Query\JoinClause`
	classJoinLateral     = `Illuminate\Database\Query\JoinLateralClause`
	classConnection      = `Illuminate\Database\ConnectionInterface`
	classDBFacade        = `Illuminate\Support\Facades\DB`
	classHigherOrder     = `Illuminate\Support\HigherOrderCollectionProxy`
	classArr             = `Illuminate\Support\Arr`
	classEnv             = `Illuminate\Support\Env`
	classMacroable       = `Illuminate\Support\Traits\Macroable`
)

var relationClasses = [discovery.NumRelationKinds]string{
	discovery.HasOne:         classHasOne,
	discovery.HasMany:        classHasMany,
	discovery.BelongsTo:      classBelongsTo,
	discovery.BelongsToMany:  classBelongsToMany,
	discovery.HasOneThrough:  classHasOneThrough,
	discovery.HasManyThrough: classHasManyThrough,
	discovery.MorphTo:        classMorphTo,
	discovery.MorphOne:       classMorphOne,
	discovery.MorphMany:      classMorphMany,
	discovery.MorphToMany:    classMorphToMany,
	discovery.MorphedByMany:  classMorphToMany,
}
