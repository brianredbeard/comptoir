import json
from dataclasses import dataclass

import structlog

logger = structlog.get_logger()


@dataclass
class RetrievedChunk:
    document_id: str
    chunk_index: int
    content: str
    score: float
    filename: str = ""
    metadata: dict[str, str] | None = None


class Retriever:
    """Finds relevant document chunks for a query using pgvector + optional FTS."""

    def __init__(self, embedding_provider, db_pool):
        self.embedding = embedding_provider
        self.db = db_pool

    async def retrieve(
        self,
        query: str,
        limit: int = 5,
        workspace_id: str | None = None,
        document_ids: list[str] | None = None,
        metadata_filter: dict[str, str] | None = None,
    ) -> list[RetrievedChunk]:
        """Retrieve relevant chunks for a query using cosine similarity.

        Args:
            query: Search query text
            limit: Maximum number of chunks to return
            workspace_id: Optional workspace filter (excludes attachments)
            document_ids: Optional document ID filter (pre-filter before ranking)
            metadata_filter: Optional JSONB containment filter (e.g., {"heading": "Introduction"})
        """
        if self.db is None:
            return []

        # Embed the query
        embeddings = await self.embedding.embed([query])
        if not embeddings:
            return []

        query_embedding = embeddings[0]

        async with self.db.acquire() as conn:
            sql = """
                SELECT dc.document_id, dc.chunk_index, dc.content,
                       1 - (dc.embedding <=> $1) AS score,
                       COALESCE(d.filename, '') AS filename,
                       dc.metadata
                FROM document_chunks dc
                LEFT JOIN documents d ON d.id::text = dc.document_id
                WHERE (d.status = 'ready' OR d.id IS NULL)
            """
            import numpy as np

            args: list = [np.array(query_embedding, dtype=np.float32)]

            if workspace_id:
                sql += " AND d.workspace_id = $2::uuid"
                args.append(workspace_id)

            # Server-side filtering by document IDs
            if document_ids:
                placeholders = ", ".join(
                    [
                        f"${i}"
                        for i in range(len(args) + 1, len(args) + len(document_ids) + 1)
                    ]
                )
                sql += f" AND dc.document_id IN ({placeholders})"
                args.extend(document_ids)

            # Metadata containment filter (flat scalar JSONB)
            if metadata_filter:
                param_idx = len(args) + 1
                sql += f" AND dc.metadata @> ${param_idx}::jsonb"
                args.append(json.dumps(metadata_filter))

            sql += " ORDER BY dc.embedding <=> $1 LIMIT $" + str(len(args) + 1)
            args.append(limit)

            rows = await conn.fetch(sql, *args)

        return [
            RetrievedChunk(
                document_id=str(row["document_id"]),
                chunk_index=row["chunk_index"],
                content=row["content"],
                score=float(row["score"]),
                filename=row["filename"],
                metadata=json.loads(row["metadata"])
                if isinstance(row["metadata"], str)
                else row["metadata"]
                if row["metadata"]
                else None,
            )
            for row in rows
        ]
